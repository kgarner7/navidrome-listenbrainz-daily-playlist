//go:build !wasip1

package dispatcher

import (
	"errors"
	"fmt"
	"listenbrainz-daily-playlist/retry"
	"listenbrainz-daily-playlist/testdata"
	"maps"
	"net/url"
	"strings"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/types"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("dispatchImport", func() {
	// Note, I will not be testing the "updatePlaylist" subsonic call here
	// I am assuming it just works in general (or fails).
	const URL = "https://api.listenbrainz.org/1/playlist/" + emptyUUID
	var (
		SINGLE_ARTIST = types.SongRef{
			Name:       "world.execute(me);",
			MBID:       "9980309d-3480-4e7e-89ce-fce971a452be",
			Album:      "Miracle Milk",
			AlbumMBID:  "38a8f6e1-0e34-4418-a89d-78240a367408",
			DurationMs: 211912,
			Artists:    []types.ArtistRef{{Name: "Mili", MBID: "d2a92ee2-27ce-4e71-bfc5-12e34fe8ef56"}},
		}
		MULTIPLE_ARTISTS = types.SongRef{
			Name:       "イザナ平原/夜",
			MBID:       "7e4bb014-51d5-4943-adb1-683e066a5220",
			Album:      "ゼノブレイド3 オリジナル・サウンドトラック",
			AlbumMBID:  "1471a258-3b9a-4367-a235-ac52a318616e",
			DurationMs: 249946,
			Artists: []types.ArtistRef{
				{Name: "ACE", MBID: "16563fb9-c2b5-4ab7-b5b1-7b6592f862a1"},
				{Name: "工藤ともり", MBID: "59e83bb6-e8b7-44e0-bea2-2275400850e5"},
				{Name: "CHiCO", MBID: "a2b0affd-963f-46a3-9a8d-5b9d1332ccb3"},
			},
		}
		DEFAULT_SONG_MATCH  = []types.SongRef{SINGLE_ARTIST}
		MULTIPLE_SONG_MATCH = []types.SongRef{SINGLE_ARTIST, MULTIPLE_ARTISTS}

		MATCH_SINGLE   = &types.Track{ID: "1234", Title: "world.execute(me);", Artist: "Mili", LibraryID: 1, Rating: 1}
		MATCH_MULTIPLE = &types.Track{ID: "5689", Title: "yzana plain / night", Artist: "ACE, TOMOri Kudo, CHiCO", LibraryID: 1}

		MATCHES  = []*types.Track{MATCH_SINGLE, MATCH_MULTIPLE}
		CREATORS = []string{"Mili", "ACE(工藤ともり、CHiCO)"}

		job Job

		foundMbids   []string
		missingMbids []string
	)

	mockMissing := func(found []string, missing []string) error {
		foundMbids = found
		missingMbids = missing
		return nil
	}

	BeforeEach(func() {
		job = setupDispatcherTest(ImportPlaylist)

		foundMbids = nil
		missingMbids = nil

		original := prepareMissing

		prepareMissing = mockMissing

		DeferCleanup(func() {
			prepareMissing = original
		})
	})

	It("should error if import job is missing", func() {
		err := job.Dispatch()
		Expect(err).To(Equal(retry.FatalError("attempting to call import job without import payload")))
	})

	It("should error if lbz playlist fetch fails", func() {
		job.Import = &importJob{Name: "a playlist", LbzId: emptyUUID}

		request := testdata.MakeLbzRequest(URL, "", nil)
		setupResponse(request, 404, "getPlaylist.error", nil, false)

		err := job.Dispatch()
		Expect(err).To(Equal(retry.FatalError("ListenBrainz HTTP Error. Code: 400, Error: Provided playlist ID is invalid.")))
	})

	DescribeTable("should retry on recoverable error", func(recoverable error) {
		job.Import = &importJob{Name: "a playlist", LbzId: emptyUUID}
		request := testdata.MakeLbzRequest(URL, "", nil)
		setupResponse(request, 0, "", recoverable, false)
		err := job.Dispatch()
		Expect(err).To(Equal(retry.TempError(recoverable)))
	},
		Entry("connection reset", CONNECTION_RESET),
		Entry("timeout", CONTEXT_DEADLINE),
	)

	It("should error if matcher fails", func() {
		job.Import = &importJob{Name: "a playlist", LbzId: emptyUUID}

		request := testdata.MakeLbzRequest(URL, "", nil)
		setupResponse(request, 200, "getPlaylist.success", nil, false)

		host.MatcherMock.On("MatchSongs", DEFAULT_SONG_MATCH, host.MatchOptions{Username: "username"}).Return([]*types.Track{}, errors.New("bad error"))

		err := job.Dispatch()
		Expect(err).To(Equal(retry.FatalError("bad error")))
		Expect(host.SubsonicAPIMock.Calls).To(BeEmpty())
	})

	DescribeTable("successful API calls", func(tracks []bool, rule map[int32]bool, recordMissing bool, expected ...string) {

		job.Import = &importJob{Name: "a playlist", LbzId: emptyUUID}
		job.RecordMissing = recordMissing

		job.Ratings = map[int32]bool{0: true, 1: true, 2: true, 3: true, 4: true, 5: true}
		maps.Copy(job.Ratings, rule)

		request := testdata.MakeLbzRequest(URL, "", nil)
		setupResponse(request, 200, "getPlaylist.twoTracks", nil, false)

		requestedTracks := make([]*types.Track, 2)
		for idx, track := range tracks {
			if track {
				requestedTracks[idx] = MATCHES[idx]
			}
		}

		host.MatcherMock.On("MatchSongs", MULTIPLE_SONG_MATCH, host.MatchOptions{Username: "username"}).Return(requestedTracks, nil)

		if len(expected) > 0 {
			comment := "Imported from playlist https://listenbrainz.org/playlist/00000000-0000-0000-0000-000000000000\r\nUpdated on: 0001-01-01T00:00:00Z"

			missing := []string{}
			for idx, track := range tracks {
				if !track {
					missing = append(missing, fmt.Sprintf("%s by %s", MULTIPLE_SONG_MATCH[idx].Name, CREATORS[idx]))
				}
			}

			if len(missing) > 0 {
				comment += "\r\nTracks not matched:\r\n - " + strings.Join(missing, "\r\n - ")
			}

			excluded := []string{}
			for _, track := range requestedTracks {
				if track != nil && !job.Ratings[track.Rating] {
					excluded = append(missing, fmt.Sprintf("%s by %s", track.Title, track.Artist))
				}
			}

			if len(excluded) > 0 {
				comment += "\r\nTracks excluded by rating rule:\r\n - " + strings.Join(excluded, "\r\n - ")
			}

			update := url.Values{}
			update.Set("comment", comment)
			update.Set("playlistId", "C8hOrsjiVnnHZTXqxLs57t")

			testdata.MockSubsonicResponse("username", "updatePlaylist", &update, "ping.success")

			value := url.Values{}
			value.Set("username", "username")
			testdata.MockSubsonicResponse("username", "getPlaylists", &value, "noPlaylists")

			create := url.Values{}
			create.Set("name", "a playlist")
			for _, item := range expected {
				create.Add("songId", item)
			}
			testdata.MockSubsonicResponse("username", "createPlaylist", &create, "createPlaylist")
		}

		err := job.Dispatch()
		Expect(err).To(BeNil())

		if len(expected) == 0 {
			Expect(host.SubsonicAPIMock.Calls).To(BeEmpty())
		} else {
			Expect(host.SubsonicAPIMock.Calls).To(HaveLen(3))
		}

		if recordMissing {
			expectedMissing := []string{}
			expectedResolved := []string{}

			for idx := range MULTIPLE_SONG_MATCH {
				if tracks[idx] {
					expectedResolved = append(expectedResolved, MULTIPLE_SONG_MATCH[idx].MBID)
				} else {
					expectedMissing = append(expectedMissing, MULTIPLE_SONG_MATCH[idx].MBID)
				}
			}

			Expect(missingMbids).To(Equal(expectedMissing))
			Expect(foundMbids).To(Equal(expectedResolved))
		} else {
			Expect(missingMbids).To(BeNil())
			Expect(foundMbids).To(BeNil())
		}
	},
		Entry("success, no matches found", []bool{false, false}, nil, false),
		Entry("success, no matches found, record missing", []bool{false, false}, nil, true),
		Entry("success, no rating exists, one match", []bool{true, false}, nil, false, MATCH_SINGLE.ID),
		Entry("success, no rating exists, one match", []bool{true, false}, nil, true, MATCH_SINGLE.ID),
		Entry("rating is excluded, two matches", []bool{true, true}, map[int32]bool{0: false}, false, MATCH_SINGLE.ID),
		Entry("rating is excluded, two matches, record missing", []bool{true, true}, map[int32]bool{0: false}, true, MATCH_SINGLE.ID),
		Entry("rating is not excluded, but rating map exists", []bool{true, true}, map[int32]bool{3: false, 2: false}, false, MATCH_SINGLE.ID, MATCH_MULTIPLE.ID),
		Entry("all ratings are excluded, both matches", []bool{true, true}, map[int32]bool{0: false, 1: false}, false),
	)
})
