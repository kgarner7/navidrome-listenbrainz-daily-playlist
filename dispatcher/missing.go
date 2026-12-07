package dispatcher

import (
	"encoding/json"
	"fmt"
	"listenbrainz-daily-playlist/listenbrainz"
	"listenbrainz-daily-playlist/queue"
	"listenbrainz-daily-playlist/retry"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/feeds"
	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
)

const (
	pendingPrefix  = "p:"
	resolvedPrefix = "r:"

	taskKey          = "task"
	missingConfigKey = "missingConfig"
)

func submitMissingJob() error {
	existingTask, exists, err := host.KVStoreGet(taskKey)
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

	return host.KVStoreSet(taskKey, []byte(taskId))
}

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

	return submitMissingJob()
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

	err := host.KVStoreDelete(taskKey)
	if err != nil {
		pdk.Log(pdk.LogWarn, fmt.Sprintf("Unable to delete task key: %v", err))
	}

	pendingItems, err := host.KVStoreList(pendingPrefix)
	if err != nil {
		return &retry.Error{Error: err, Retryable: false}
	}

	additionalItems := len(pendingItems) > 1000

	if len(pendingItems) > 0 {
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
		// This is preferable to the task constantly rerunning
		for _, key := range pendingItems {
			err = host.KVStoreDelete(key)
			if err != nil {
				pdk.Log(pdk.LogWarn, fmt.Sprintf("Unable to delete completed task key %s: %v", key[2:], err))
			}
		}

		pdk.Log(pdk.LogInfo, fmt.Sprintf("Successfully resolved %d missing items", len(metadata)))

	}

	// Reschedule this task if there are additional pending items
	if additionalItems {
		taskId, err := host.TaskEnqueue(queue.LbzQueueName, []byte(`{"jobType": "process-missing"}`))
		if err != nil {
			return &retry.Error{Error: err}
		}

		err = host.KVStoreSet(taskKey, []byte(taskId))
		if err != nil {
			return &retry.Error{Error: err}
		}
	} else {
		keys, err := host.KVStoreList(resolvedPrefix)
		if err != nil {
			return &retry.Error{Error: err}
		}

		// This should never fail as it is fetched on plugin init.
		// But just in case...
		formats, err := GetMissingConfig()
		if err != nil {
			return &retry.Error{Error: err}
		}

		// save the current missing song config. If this config changes
		// we want to re-queue this job to regenerate the configuration
		payload, err := json.Marshal(formats)
		if err != nil {
			return &retry.Error{Error: err}
		}

		err = host.KVStoreSet(missingConfigKey, payload)
		if err != nil {
			return &retry.Error{Error: err}
		}

		items, err := host.KVStoreGetMany(keys)
		if err != nil {
			return &retry.Error{Error: err}
		}

		if formats.JSON {
			err = saveJsonFile(items)
			if err != nil {
				return &retry.Error{Error: err}
			}
		}

		if formats.RSS {
			err = saveRssFine(items)
			if err != nil {
				return &retry.Error{Error: err}
			}
		}
	}

	return nil
}

func saveJsonFile(items map[string][]byte) error {
	path := host.StorageGetStoragePath()

	jsonOut := filepath.Join(path, "missing.json")
	file, err := os.Create(jsonOut)
	if err != nil {
		return err
	}

	defer file.Close()

	_, err = file.WriteString("[\n  ")
	if err != nil {
		return err
	}

	idx := len(items)
	for _, payload := range items {
		_, err = file.Write(payload)
		if err != nil {
			return err
		}

		idx--

		if idx != 0 {
			_, err = file.Write([]byte(",\n  "))
			if err != nil {
				return err
			}
		}

	}

	_, err = file.WriteString("\n]")
	if err != nil {
		return err
	}

	err = file.Sync()
	return err
}

func saveRssFine(items map[string][]byte) error {
	path := host.StorageGetStoragePath()

	jsonOut := filepath.Join(path, "missing.rss")
	file, err := os.Create(jsonOut)
	if err != nil {
		return err
	}

	feedItems := []*feeds.Item{}

	feed := &feeds.Feed{
		Title:       "ListenBrainz Daily Playlist Missing Items",
		Link:        &feeds.Link{Href: "https://listenbrainz.org"},
		Description: "A collection of songs recommended by ListenBrainz playlists not in your library",
		Author:      &feeds.Author{Name: "ListenBrainz"},
	}

	for key := range items {
		var collapsed CollapsedRecording

		err := json.Unmarshal(items[key], &collapsed)
		if err != nil {
			pdk.Log(pdk.LogError, fmt.Sprintf("Unable to parse cached recording: %v", err))

			deleteErr := host.KVStoreDelete(key)
			if deleteErr != nil {
				pdk.Log(pdk.LogError, fmt.Sprintf("Unable to delete malformed data (%s): %v", key, deleteErr))
			}
			continue
		}

		content := ""

		title := fmt.Sprintf(
			`<h1>%s on <a target="_blank" rel="noreferrer noopener" href="https://musicbrainz.org/release/%s">%s</a></h1>`,
			collapsed.Name, collapsed.AlbumMbid, collapsed.Album,
		)

		image := fmt.Sprintf(
			`<div><img src="https://coverartarchive.org/release/%s/front-500" alt="%s" width="500px" height="500px" /></div>`,
			collapsed.AlbumMbid, collapsed.Album,
		)

		urls := ""
		if len(collapsed.URLS) > 0 {
			var urlContent strings.Builder

			for _, item := range collapsed.URLS {
				types := strings.Join(item.Types, ", ")

				fmt.Fprintf(&urlContent, `<li>%s: <a target="_blank" rel="noreferrer noopener" href="%s">%s</url>`,
					types, item.URL, item.URL)
			}

			urls = fmt.Sprintf(`<div><h4>Available at:</h4><ul>%s</ul>`, urlContent.String())
		}

		if len(collapsed.Artists) == 1 {
			content = fmt.Sprintf(`<div>
				%s
				<h3>By <a target="_blank" rel="noreferrer noopener" href="https://musicbrainz.org/artist/%s">%s</a></h3>
				%s
				%s
			</div>`,
				title, collapsed.Artists[0].MBID, collapsed.Artists[0].Name, image, urls,
			)
		} else {
			var artists strings.Builder

			for _, artist := range collapsed.Artists {
				fmt.Fprintf(&artists, `<li><a target="_blank" rel="noreferrer noopener" href="https://musicbrainz.org/artist/%s">%s</a></li>`, artist.MBID, artist.Name)
			}

			content = fmt.Sprintf(`<div>
				%s
				<h3>By %s</h3>
				<ul>%s</ul>
				%s
				%s
			</div>`,
				title, collapsed.Artist, artists.String(), image, urls,
			)
		}

		item := feeds.Item{
			Author:  &feeds.Author{Name: collapsed.Artist},
			Content: content,
			Link: &feeds.Link{
				Href: "https://musicbrainz.org/recording/" + collapsed.MBID,
			},
			Id:    collapsed.MBID,
			Title: collapsed.Name,
		}

		if collapsed.FirstDate != "" {
			created, err := time.Parse(time.DateOnly, collapsed.FirstDate)
			if err == nil {
				item.Created = created
			} else {
				pdk.Log(pdk.LogWarn, fmt.Sprintf("Unable to parse date %s: %v", collapsed.FirstDate, err))
			}

		}

		feedItems = append(feedItems, &item)
	}

	feed.Items = feedItems
	contents, err := feed.ToRss()
	if err != nil {
		return err
	}

	_, err = file.WriteString(contents)
	return err
}

var (
	prepareMissing = record
)
