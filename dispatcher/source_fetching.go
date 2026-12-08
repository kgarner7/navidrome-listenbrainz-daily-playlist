package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"listenbrainz-daily-playlist/listenbrainz"
	"listenbrainz-daily-playlist/queue"
	"listenbrainz-daily-playlist/retry"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
)

func (j *Job) dispatchSourceFetching() *retry.Error {
	if j.Patch == nil {
		return retry.FatalError("attempting to dispatch patch fetch without patch")
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf("Searching ListenBrainz for generated playlists for %s", j.Username))

	playlists, err := listenbrainz.GetCreatedForPlaylists(j.LbzUsername, j.LbzToken)
	if err != nil {
		pdk.Log(pdk.LogError, fmt.Sprintf("Failed to fetch playlists for user %s: %v", j.Username, err.Error))
		return err
	}

	var ignoredError error = nil

	for _, source := range j.Patch.Sources {
		playlistId := ""

		for _, plsMetadata := range playlists {
			if plsMetadata.Extension.Extension.AdditionalMetadata.AlgorithmMetadata.SourcePatch == source.SourcePatch {
				playlistId = listenbrainz.GetIdentifier(plsMetadata.Identifier)
				break
			}
		}

		if playlistId == "" {
			newErr := fmt.Errorf("no playlist for ListenBrainz user `%s` found with algorithm/source patch `%s`", j.LbzUsername, source.SourcePatch)
			ignoredError = errors.Join(ignoredError, newErr)
			pdk.Log(pdk.LogError, newErr.Error())
			continue
		}

		newJob := Job{
			JobType:       ImportPlaylist,
			Username:      j.Username,
			LbzUsername:   j.LbzUsername,
			LbzToken:      j.LbzToken,
			Ratings:       j.Ratings,
			RecordMissing: j.RecordMissing,
			Import: &importJob{
				Name:  source.PlaylistName,
				LbzId: playlistId,
			},
		}

		payload, serializeErr := json.Marshal(newJob)
		if serializeErr != nil {
			pdk.Log(pdk.LogError, fmt.Sprintf("Error serializing import job: %v", serializeErr))
			ignoredError = errors.Join(ignoredError, serializeErr)
			continue
		}

		_, taskErr := host.TaskEnqueue(queue.LbzQueueName, payload)
		if taskErr != nil {
			return retry.TempError(taskErr)
		}
	}

	if ignoredError != nil {
		return &retry.Error{Error: ignoredError, Retryable: false}
	}

	return nil
}
