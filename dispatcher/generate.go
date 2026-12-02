package dispatcher

import (
	"fmt"
	"listenbrainz-daily-playlist/listenbrainz"
	"listenbrainz-daily-playlist/retry"
	"listenbrainz-daily-playlist/subsonic"
	"strings"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	"github.com/navidrome/navidrome/plugins/pdk/go/types"
)

func (j *Job) dispatchGenerate() *retry.Error {
	if j.Generate == nil {
		return retry.FatalError("attempting to call generate job without generate payload")
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf("Generating playlist `%s` for user %s", j.Generate.Name, j.Username))

	now := time.Now()

	recommendations, err := listenbrainz.GetRecommendations(j.LbzUsername, j.LbzToken)
	if err != nil {
		pdk.Log(pdk.LogError, fmt.Sprintf("Unable to fetch recommendations for user %s: %v", j.Username, err.Error))
		return err
	}

	mbids := make([]string, len(recommendations.Payload.MBIDs))
	for idx, recording := range recommendations.Payload.MBIDs {
		mbids[idx] = recording.RecordingMBID
	}

	metadata, err := listenbrainz.LookupRecordings(mbids, j.LbzToken)
	if err != nil {
		pdk.Log(pdk.LogError, fmt.Sprintf("Unable to lookup %d recordings for user %s: %v", len(mbids), j.Username, err.Error))
		return err
	}

	allowedSongs := []*types.Track{}
	notPlayed := []*types.Track{}

	tracks := make([]types.SongRef, len(mbids))

	for idx, mbid := range mbids {
		recordingMetadata, ok := metadata[mbid]
		if !ok {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("Warning: track with mbid %s not found in metadata lookup. Skipping", mbid))
			continue
		}

		tracks[idx].Album = recordingMetadata.Release.Name
		tracks[idx].AlbumMBID = recordingMetadata.Release.MBID
		tracks[idx].DurationMs = recordingMetadata.Recording.Length
		tracks[idx].Name = recordingMetadata.Recording.Name
		tracks[idx].MBID = mbid

		if len(recordingMetadata.Recording.ISRCs) > 0 {
			tracks[idx].ISRC = recordingMetadata.Recording.ISRCs[0]
		}

		tracks[idx].Artists = make([]types.ArtistRef, len(recordingMetadata.Artist.Artists))

		for artistIdx, artist := range recordingMetadata.Artist.Artists {
			tracks[idx].Artists[artistIdx].Name = artist.Name
			tracks[idx].Artists[artistIdx].MBID = artist.ArtistMbid
		}
	}

	matches, matchErr := host.MatcherMatchSongs(tracks, host.MatchOptions{Username: j.Username})

	if matchErr != nil {
		return &retry.Error{Error: matchErr, Retryable: false}
	}

	missing := []string{}
	excluded := []string{}
	recentCount := 0

	for idx, song := range matches {
		if song != nil {
			if !j.Ratings[song.Rating] {
				excluded = append(excluded, song.Title+" by "+song.Artist)
				continue
			}

			if song.PlayDate == nil {
				notPlayed = append(notPlayed, song)
				continue
			}

			playTime := time.Unix(*song.PlayDate, 0)

			if now.Sub(playTime).Hours() < float64(j.Generate.TrackAge*24) {
				recentCount += 1
				pdk.Log(pdk.LogTrace, fmt.Sprintf("Excluding track `%s` for being played recently", song.Title))
				continue
			}

			allowedSongs = append(allowedSongs, song)
		} else {
			track := metadata[mbids[idx]]
			missing = append(missing, track.Recording.Name+" by "+track.Artist.Name)
		}
	}

	if len(allowedSongs) < 50 {
		unlistenedCount := min(50-len(allowedSongs), len(notPlayed))
		allowedSongs = append(allowedSongs, notPlayed[0:unlistenedCount]...)
	}

	songIds := []string{}

	if j.Generate.ArtistLimit == 0 {
		for _, song := range allowedSongs[:min(len(allowedSongs), 50)] {
			songIds = append(songIds, song.ID)
		}
	} else {
		artistCredits := map[string]int{}

	outer:
		for _, song := range allowedSongs {
			for _, artist := range song.Participants {
				if artist.Role == "artist" {
					count := artistCredits[artist.ID]
					if count >= j.Generate.ArtistLimit {
						continue outer
					}
				}
			}

			songIds = append(songIds, song.ID)
			if len(songIds) == 50 {
				break outer
			}

			for _, artist := range song.Participants {
				if artist.Role == "artist" {
					artistCredits[artist.ID] += 1
				}
			}
		}
	}

	recsUpdated := time.Unix(recommendations.Payload.LastUpdated, recommendations.Payload.LastUpdated).Format(time.RFC1123)

	comment := fmt.Sprintf(
		"Jams generated on %s with %d recommendations generated on %s."+
			"\r\nExcluded by rating rules: \r\n - %s\r\nTracks not found in library: \r\n - %s\r\nExcluded for being recent: %d",
		now.Format(time.RFC1123), len(mbids), recsUpdated,
		strings.Join(excluded, "\r\n - "),
		strings.Join(missing, "\r\n - "),
		recentCount,
	)

	err = subsonic.UpdatePlaylist(j.Username, j.Generate.Name, comment, songIds)

	if j.RecordMissing {
		found := []string{}
		missing := []string{}

		for idx := range matches {
			mbid := tracks[idx].MBID

			// This can happen if the track is not found in LBZ cache
			if mbid == "" {
				continue
			}

			if matches[idx] != nil {
				found = append(found, tracks[idx].MBID)
			} else {
				missing = append(missing, tracks[idx].MBID)
			}
		}

		missingErr := prepareMissing(found, missing)

		if missingErr != nil {
			pdk.Log(pdk.LogError, fmt.Sprintf("Failed to record missing/found tracks: %v", missingErr))
		}
	}

	if err != nil {
		pdk.Log(pdk.LogError, fmt.Sprintf("Unable to import playlist `%s` for user %s: %v", j.Generate.Name, j.Username, err.Error))
		return err
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf("Successfully generated playlist `%s` for user %s", j.Generate.Name, j.Username))
	return nil
}
