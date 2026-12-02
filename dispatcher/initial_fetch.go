package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"listenbrainz-daily-playlist/queue"
	"listenbrainz-daily-playlist/subsonic"
	"net/url"
	"strconv"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
)

func parseRatings(ratingString []string) map[int32]bool {
	ratings := map[int32]bool{}

	for _, rating := range ratingString {
		ratingInt, err := strconv.ParseInt(rating, 10, 32)
		if err != nil {
			continue
		}

		if ratingInt >= 0 && ratingInt <= 5 {
			ratings[int32(ratingInt)] = true
		}
	}

	if len(ratings) == 0 {
		ratings = map[int32]bool{0: true, 1: true, 2: true, 3: true, 4: true, 5: true}
	}

	return ratings
}

func InitialFetch() error {
	users, err := GetConfig()
	if err != nil {
		return err
	}

	nowTs := time.Now()

	missing := []string{}
	olderThanThreeHours := []string{}

	jobs := []Job{}

	recordMissing, present := pdk.GetConfig("recordMissingSongs")
	shouldRecord := present && recordMissing == "true"

	for _, user := range users {
		playlistResp, err := subsonic.Call("getPlaylists", user.NDUsername, &url.Values{"username": []string{user.NDUsername}})
		if err != nil {
			return errors.New("failed to fetch playlists on initial fetch")
		}

		fetchedSources := []source{}
		rating := parseRatings(user.Ratings)

		if len(user.Sources) > 0 {
			for _, source := range user.Sources {
				pls := subsonic.FindExistingPlaylist(playlistResp, source.PlaylistName)

				if pls == nil {
					missing = append(missing, fmt.Sprintf("User: `%s`, Source: `%s`", user.NDUsername, source.PlaylistName))
					fetchedSources = append(fetchedSources, source)
					continue
				}

				if nowTs.Sub(pls.Changed) > 3*time.Hour {
					olderThanThreeHours = append(olderThanThreeHours, fmt.Sprintf("User: `%s`, Source: `%s`", user.NDUsername, source.PlaylistName))
					fetchedSources = append(fetchedSources, source)
				}
			}
		}

		if len(fetchedSources) > 0 {
			jobs = append(jobs, Job{
				JobType:       FetchPatches,
				Username:      user.NDUsername,
				LbzUsername:   user.LbzUsername,
				LbzToken:      user.LbzToken,
				Ratings:       rating,
				RecordMissing: shouldRecord,
				Patch: &patchJob{
					Sources: fetchedSources,
				},
			})
		}

		if user.GeneratePlaylist && user.GeneratedPlaylist != "" {
			pls := subsonic.FindExistingPlaylist(playlistResp, user.GeneratedPlaylist)
			shouldGenerate := false

			if pls == nil {
				missing = append(missing, fmt.Sprintf("User: `%s`, Source: `%s`", user.NDUsername, user.GeneratedPlaylist))
				shouldGenerate = true
			} else if nowTs.Sub(pls.Changed) > 3*time.Hour {
				olderThanThreeHours = append(olderThanThreeHours, fmt.Sprintf("User: `%s`, Source: `%s`", user.NDUsername, user.GeneratedPlaylist))
				shouldGenerate = true
			}

			if shouldGenerate {
				jobs = append(jobs, Job{
					JobType:       GenerateJams,
					Username:      user.NDUsername,
					LbzUsername:   user.LbzUsername,
					LbzToken:      user.LbzToken,
					Ratings:       rating,
					RecordMissing: shouldRecord,
					Generate: &generationJob{
						Name:        user.GeneratedPlaylist,
						ArtistLimit: user.GeneratedPlaylistArtistLimit,
						TrackAge:    user.GeneratedPlaylistTrackAge,
					},
				})
			}
		}

		if len(user.Playlists) > 0 {
			for _, item := range user.Playlists {
				pls := subsonic.FindExistingPlaylist(playlistResp, item.Name)
				shouldImport := false

				if pls == nil {
					missing = append(missing, fmt.Sprintf("User: `%s`, Source: `%s`", user.NDUsername, item.Name))
					shouldImport = true
				} else if !item.OneTime && nowTs.Sub(pls.Changed) > 3*time.Hour {
					olderThanThreeHours = append(olderThanThreeHours, fmt.Sprintf("User: `%s`, Source: `%s`", user.NDUsername, item.Name))
					shouldImport = true
				}

				if shouldImport {
					jobs = append(jobs, Job{
						JobType:       ImportPlaylist,
						Username:      user.NDUsername,
						LbzUsername:   user.LbzUsername,
						LbzToken:      user.LbzToken,
						Ratings:       rating,
						RecordMissing: shouldRecord,
						Import: &importJob{
							Name:  item.Name,
							LbzId: item.LbzId,
						},
					})
				}
			}
		}
	}

	if len(jobs) > 0 {
		pdk.Log(pdk.LogInfo,
			fmt.Sprintf("Missing or outdated playlists, fetching on initial sync. Missing: %v, Outdated: %v",
				missing,
				olderThanThreeHours,
			))

		for _, job := range jobs {
			payload, err := json.Marshal(job)
			if err != nil {
				return err
			}

			_, err = host.TaskEnqueue(queue.LbzQueueName, payload)
			if err != nil {
				return err
			}
		}
	} else {
		pdk.Log(pdk.LogInfo, "No missing/outdated playlists, not fetching")
	}

	return nil
}
