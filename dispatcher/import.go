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

func (j *Job) dispatchImport() *retry.Error {
	if j.Import == nil {
		return retry.FatalError("attempting to call import job without import payload")
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf("Importing playlist `%s` (%s)", j.Import.Name, j.Import.LbzId))

	playlist, err := listenbrainz.GetPlaylist(j.Import.LbzId, j.LbzToken)
	if err != nil {
		pdk.Log(pdk.LogError, fmt.Sprintf("Unable to import playlist %s: %v", j.Import.LbzId, err.Error))
		return err
	}

	tracks := make([]types.SongRef, len(playlist.Tracks))

	for idx, track := range playlist.Tracks {
		mbid := listenbrainz.GetIdentifier(track.Identifier[0])
		tracks[idx].Album = track.Album
		tracks[idx].AlbumMBID = track.Extension.Track.AdditionalMetadata.ReleaseMbid
		tracks[idx].DurationMs = track.Duration
		tracks[idx].Name = track.Title
		tracks[idx].MBID = mbid

		tracks[idx].Artists = make([]types.ArtistRef, len(track.Extension.Track.AdditionalMetadata.Artists))

		for artistIdx, artist := range track.Extension.Track.AdditionalMetadata.Artists {
			tracks[idx].Artists[artistIdx].Name = artist.ArtistCreditName
			tracks[idx].Artists[artistIdx].MBID = artist.MBID
		}
	}

	matches, matchErr := host.MatcherMatchSongs(tracks, host.MatchOptions{Username: j.Username})

	if matchErr != nil {
		return &retry.Error{Error: matchErr, Retryable: false}
	}

	songIds := []string{}
	missingStr := []string{}
	excludedStr := []string{}

	for idx, song := range matches {
		if song != nil {
			if j.Ratings[song.Rating] {
				songIds = append(songIds, song.ID)
			} else {
				excludedStr = append(excludedStr, fmt.Sprintf("%s by %s", song.Title, song.Artist))
			}
		} else {
			missingStr = append(missingStr, fmt.Sprintf("%s by %s", tracks[idx].Name, playlist.Tracks[idx].Creator))
		}
	}

	name := j.Import.Name

	if len(songIds) > 0 {
		comment := fmt.Sprintf("Imported from playlist %s\r\nUpdated on: %s", playlist.Identifier, playlist.Date.Format(time.RFC3339))

		if len(missingStr) > 0 {
			comment += "\r\nTracks not matched:\r\n - " + strings.Join(missingStr, "\r\n - ")
		}

		if len(excludedStr) > 0 {
			comment += "\r\nTracks excluded by rating rule:\r\n - " + strings.Join(excludedStr, "\r\n - ")
		}

		err = subsonic.UpdatePlaylist(j.Username, name, comment, songIds)
	} else {
		err = nil
	}

	if j.RecordMissing {
		found := []string{}
		missing := []string{}

		for idx := range matches {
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
		pdk.Log(pdk.LogError, fmt.Sprintf("Failed to import playlist `%s` for user %s: %v", name, j.Username, err.Error))
		return err
	}

	if len(songIds) == 0 {
		pdk.Log(pdk.LogWarn, fmt.Sprintf("No matching files found for playlist %s. Refusing to create/update", name))
	} else {
		pdk.Log(pdk.LogInfo, fmt.Sprintf("Successfully processed playlist `%s` for user %s", name, j.Username))
	}
	return nil
}
