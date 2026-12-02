package dispatcher

import (
	"encoding/json"
	"fmt"
	"listenbrainz-daily-playlist/listenbrainz"
	"listenbrainz-daily-playlist/queue"
	"listenbrainz-daily-playlist/retry"
	"os"
	"path/filepath"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
)

const (
	pendingPrefix  = "p:"
	resolvedPrefix = "r:"

	taskQueueIdLen = 50
	storageCap     = int64(10_000_000)
)

func record(found []string, missing []string) error {
	if len(found) == 0 && len(missing) == 0 {
		return nil
	}

	// Process deletes now. Try to delete pending keys and resolved ones
	// An error here most likely means that the database is broken, make it fatal
	for _, key := range found {
		err := host.KVStoreDelete(pendingPrefix + key)
		if err != nil {
			return err
		}

		err = host.KVStoreDelete(resolvedPrefix + key)
		if err != nil {
			return err
		}
	}

	// Enqueue missing items only if they don't already exist
	allFound := true

	for _, key := range missing {
		exists, err := host.KVStoreHas(resolvedPrefix + key)
		if err != nil {
			return err
		}

		if !exists {
			err = host.KVStoreSet(pendingPrefix+key, []byte{})
			if err != nil {
				return err
			}

			allFound = false
		}
	}

	if allFound {
		return nil
	}

	existingTask, exists, err := host.KVStoreGet("task")
	if err != nil {
		return err
	}

	if exists {
		err := host.TaskCancel(string(existingTask))
		if err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("Unable to cancel pending task: %v", err))
		}
	}

	taskId, err := host.TaskEnqueue(queue.LbzQueueName, []byte(`{"jobType": "process-missing"}`))
	if err != nil {
		return err
	}

	err = host.KVStoreSet("task", []byte(taskId))
	return err
}

func lbzToCachedRecording(key string, item listenbrainz.LbzMetadataLookup) CollapsedRecording {
	artists := make([]artist, len(item.Artist.Artists))

	for idx, artist := range item.Artist.Artists {
		artists[idx].MBID = artist.ArtistMbid
		artists[idx].Name = artist.Name
	}

	urlMap := map[string]*collapsedUrl{}

	for _, url := range item.Recording.URLS {
		existing, ok := urlMap[url.URL]
		if ok {
			existing.Types = append(existing.Types, url.Type)
		} else {
			urlMap[url.URL] = &collapsedUrl{
				Types: []string{url.Type},
				URL:   url.URL,
			}
		}
	}

	urls := make([]collapsedUrl, 0, len(urlMap))
	for _, urlItem := range urlMap {
		urls = append(urls, *urlItem)
	}

	collapsed := CollapsedRecording{
		Album:     item.Release.Name,
		AlbumMbid: item.Release.MBID,
		Artist:    item.Artist.Name,
		Artists:   artists,
		FirstDate: item.Recording.FirstDate,
		ISRSs:     item.Recording.ISRCs,
		Length:    item.Recording.Length,
		MBID:      key,
		Name:      item.Recording.Name,
		URLS:      urls,
	}

	return collapsed
}

func (j *Job) dispatchMissing() *retry.Error {
	pdk.Log(pdk.LogInfo, "Resolving missing songs")

	err := host.KVStoreDelete("task")
	if err != nil {
		pdk.Log(pdk.LogWarn, fmt.Sprintf("Unable to delete task key: %v", err))
	}

	pendingItems, err := host.KVStoreList("p:")
	if err != nil {
		return &retry.Error{Error: err, Retryable: false}
	}

	additionalItems := len(pendingItems) > 1000

	// ListenBrainz only can handle up to 1000 recordings at a time
	if additionalItems {
		pendingItems = pendingItems[:1000]
	}

	mbids := make([]string, len(pendingItems))
	for idx := range pendingItems {
		mbids[idx] = pendingItems[idx][2:]
	}

	metadata, retryErr := listenbrainz.LookupRecordings(mbids, "")
	if retryErr != nil {
		return retryErr
	}

	for key := range metadata {
		collapsed := lbzToCachedRecording(key, metadata[key])
		payload, err := json.Marshal(collapsed)
		if err != nil {
			return &retry.Error{Error: err}
		}

		err = host.KVStoreSet(resolvedPrefix+key, payload)
		if err != nil {
			return &retry.Error{Error: err}
		}
	}

	// Note: this will remove items pending items that don't exist in the LBZ cache as well
	// This is preferrable to the task constantly rerunning
	for _, key := range pendingItems {
		err = host.KVStoreDelete(key)
		if err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("Unable to delete completed task key %s: %v", key[2:], err))
		}
	}

	// Reschedule this task if there are additional pending items
	if additionalItems {
		taskId, err := host.TaskEnqueue(queue.LbzQueueName, []byte(`{"jobType": "process-missing"}`))
		if err != nil {
			return &retry.Error{Error: err}
		}

		err = host.KVStoreSet("task", []byte(taskId))
		if err != nil {
			return &retry.Error{Error: err}
		}
	} else {
		keys, err := host.KVStoreList("r")
		if err != nil {
			return &retry.Error{Error: err}
		}

		path := host.StorageGetStoragePath()

		jsonOut := filepath.Join(path, "missing.json")
		file, err := os.Create(jsonOut)
		if err != nil {
			return &retry.Error{Error: err}
		}

		defer file.Close()

		_, err = file.WriteString("[\n  ")
		if err != nil {
			return &retry.Error{Error: err}
		}

		for idx, key := range keys {
			data, ok, err := host.KVStoreGet(key)
			if err != nil {
				return &retry.Error{Error: err}
			}

			if !ok {
				continue
			}

			_, err = file.Write(data)
			if err != nil {
				return &retry.Error{Error: err}
			}

			if idx != len(keys)-1 {
				_, err = file.Write([]byte(",\n  "))
				if err != nil {
					return &retry.Error{Error: err}
				}
			}
		}

		_, err = file.WriteString("\n]")
		if err != nil {
			return &retry.Error{Error: err}
		}

		err = file.Sync()
		if err != nil {
			return &retry.Error{Error: err}
		}
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf("Successfully resolved %d missing items", len(metadata)))

	return nil
}

var (
	prepareMissing = record
)
