//go:build !wasip1

package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"listenbrainz-daily-playlist/listenbrainz"
	"listenbrainz-daily-playlist/retry"
	"listenbrainz-daily-playlist/testdata"
	"net/url"
	"strings"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	"github.com/navidrome/navidrome/plugins/pdk/go/types"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
)

var _ = Describe("Configs", func() {
	const (
		lbzEndpoint = "https://api.listenbrainz.org/1"
		lbzToken    = "00000000-0000-0000-0000-000000000000"
		lbzUser     = "lbzUsername"
		user        = "username"
	)

	var (
		recRequest    host.HTTPRequest
		lookupRequest host.HTTPRequest
		songs         = []types.SongRef{
			{
				Name: "world.execute(me);", MBID: "9980309d-3480-4e7e-89ce-fce971a452be", ISRC: "TCJPE1657482", Artist: "", ArtistMBID: "", Artists: []types.ArtistRef{types.ArtistRef{ID: "", Name: "Mili", MBID: "d2a92ee2-27ce-4e71-bfc5-12e34fe8ef56", SortName: "", Role: "", SubRole: ""}}, Album: "Miracle Milk", AlbumMBID: "38a8f6e1-0e34-4418-a89d-78240a367408", Duration: 0, DurationMs: 211912,
			},
		}
		userOption = host.MatchOptions{Username: user}

		mockFound      []string
		mockMissing    []string
		mockMissingErr error

		mockRecordMissing = func(found []string, missing []string) error {
			mockFound = found
			mockMissing = missing
			return mockMissingErr
		}
	)

	BeforeEach(func() {
		pdk.ResetMock()
		pdk.PDKMock.Calls = nil
		pdk.PDKMock.ExpectedCalls = nil
		pdk.PDKMock.On("Log", mock.Anything, mock.Anything).Maybe()

		host.HTTPMock.Calls = nil
		host.HTTPMock.ExpectedCalls = nil
		host.MatcherMock.Calls = nil
		host.MatcherMock.ExpectedCalls = nil
		host.SubsonicAPIMock.Calls = nil
		host.SubsonicAPIMock.ExpectedCalls = nil
		host.TaskMock.Calls = nil
		host.TaskMock.ExpectedCalls = nil

		recRequest = testdata.MakeLbzRequest(
			fmt.Sprintf("%s/cf/recommendation/user/%s/recording?count=1000", lbzEndpoint, lbzUser),
			lbzToken,
			nil,
		)

		payload := listenbrainz.RecLookup{RecordingMbids: []string{"9980309d-3480-4e7e-89ce-fce971a452be"}, Inc: "artist release"}
		payloadBytes, jsonErr := json.Marshal(payload)
		Expect(jsonErr).To(BeNil())
		lookupRequest = testdata.MakeLbzRequest(lbzEndpoint+"/metadata/recording", lbzToken, payloadBytes)

		mockFound = nil
		mockMissing = nil
		mockMissingErr = nil
		prepareMissing = mockRecordMissing

		DeferCleanup(func() {
			prepareMissing = record
		})
	})

	Describe("errors", func() {
		var j Job
		BeforeEach(func() {
			j = Job{
				JobType:     GenerateJams,
				Ratings:     map[int32]bool{0: true, 1: false, 2: true, 3: true, 4: true, 5: true},
				Username:    user,
				LbzToken:    lbzToken,
				LbzUsername: "lbzUsername",
				Generate:    &generationJob{Name: "Generate", TrackAge: 60, ArtistLimit: 2},
			}
		})

		It("should fail if generate does not exist", func() {
			j.Generate = nil
			err := j.Dispatch()
			Expect(err).To(Equal(retry.FatalError("attempting to call generate job without generate payload")))
			Expect(host.HTTPMock.Calls).To(BeEmpty())
		})

		It("should fail if unable to get recommendations", func() {
			setupResponse(recRequest, 0, "", errors.New("nope"), false)
			err := j.Dispatch()
			Expect(err).To(Equal(retry.FatalError("nope")))
			host.HTTPMock.AssertCalled(GinkgoT(), "Send", recRequest)
			Expect(host.HTTPMock.Calls).To(HaveLen(1))
			Expect(host.MatcherMock.Calls).To(HaveLen(0))

		})

		It("should fail if unable to lookup recordings", func() {
			setupResponse(recRequest, 200, "getRecommendations.success", nil, false)
			setupResponse(lookupRequest, 0, "", errors.New("nope 2"), false)
			err := j.Dispatch()
			Expect(err).To(Equal(retry.FatalError("nope 2")))
			Expect(host.HTTPMock.Calls).To(HaveLen(2))
			Expect(host.MatcherMock.Calls).To(HaveLen(0))
		})

		It("should fail if matcher fails to lookup", func() {
			setupResponse(recRequest, 200, "getRecommendations.success", nil, false)
			setupResponse(lookupRequest, 200, "lookupMetadata.success", nil, false)
			host.MatcherMock.On("MatchSongs", songs, userOption).Return(nil, errors.New("nope 3"))
			err := j.Dispatch()
			Expect(err).To(Equal(retry.FatalError("nope 3")))
			Expect(host.HTTPMock.Calls).To(HaveLen(2))
			Expect(host.MatcherMock.Calls).To(HaveLen(1))
			Expect(host.SubsonicAPIMock.Calls).To(HaveLen(0))
		})

		It("should fail if unable to update playlist", func() {
			setupResponse(recRequest, 200, "getRecommendations.success", nil, false)
			setupResponse(lookupRequest, 200, "lookupMetadata.success", nil, false)
			host.MatcherMock.On("MatchSongs", songs, userOption).Return(nil, nil)
			testdata.MockSubsonicResponse(user, "getPlaylists", &url.Values{"username": []string{user}}, "error")
			err := j.Dispatch()
			Expect(err).To(Equal(retry.FatalError("subsonic status is not ok: (40) Wrong username or password")))
			Expect(host.HTTPMock.Calls).To(HaveLen(2))
			Expect(host.MatcherMock.Calls).To(HaveLen(1))
			Expect(host.SubsonicAPIMock.Calls).To(HaveLen(1))
		})

		It("should fail if unable to update playlist while also failing record found", func() {
			j.RecordMissing = true
			setupResponse(recRequest, 200, "getRecommendations.success", nil, false)
			setupResponse(lookupRequest, 200, "lookupMetadata.success", nil, false)
			host.MatcherMock.On("MatchSongs", songs, userOption).Return([]*types.Track{{}}, nil)
			testdata.MockSubsonicResponse(user, "getPlaylists", &url.Values{"username": []string{user}}, "error")
			err := j.Dispatch()
			Expect(err).To(Equal(retry.FatalError("subsonic status is not ok: (40) Wrong username or password")))
			Expect(host.HTTPMock.Calls).To(HaveLen(2))
			Expect(host.MatcherMock.Calls).To(HaveLen(1))
			Expect(host.SubsonicAPIMock.Calls).To(HaveLen(1))
			Expect(mockMissing).To(BeEmpty())
			Expect(mockFound).To(Equal([]string{"9980309d-3480-4e7e-89ce-fce971a452be"}))

		})

		It("should fail if unable to update playlist while also failing record missing", func() {
			j.RecordMissing = true
			setupResponse(recRequest, 200, "getRecommendations.success", nil, false)
			setupResponse(lookupRequest, 200, "lookupMetadata.success", nil, false)
			host.MatcherMock.On("MatchSongs", songs, userOption).Return([]*types.Track{nil}, nil)
			testdata.MockSubsonicResponse(user, "getPlaylists", &url.Values{"username": []string{user}}, "error")
			mockMissingErr = errors.New("nope 4")
			err := j.Dispatch()
			Expect(err).To(Equal(retry.FatalError("subsonic status is not ok: (40) Wrong username or password")))
			Expect(host.HTTPMock.Calls).To(HaveLen(2))
			Expect(host.MatcherMock.Calls).To(HaveLen(1))
			Expect(host.SubsonicAPIMock.Calls).To(HaveLen(1))
			Expect(mockFound).To(BeEmpty())
			Expect(mockMissing).To(Equal([]string{"9980309d-3480-4e7e-89ce-fce971a452be"}))
		})

		generateDuplicateArtist := func(count int) []*types.Track {
			tracks := make([]*types.Track, count)
			for idx := range tracks {
				tracks[idx] = &types.Track{ID: "1", Participants: []types.ArtistRef{{ID: "1", Role: "artist"}}}
			}
			return tracks
		}

		DescribeTable("success", func(artistLimit int, trackAge int, tracks []*types.Track, expected []string) {
			j.Generate.ArtistLimit = artistLimit
			j.Generate.TrackAge = trackAge
			setupResponse(recRequest, 200, "getRecommendations.success", nil, false)
			setupResponse(lookupRequest, 200, "lookupMetadata.success", nil, false)
			testdata.MockSubsonicResponse(user, "getPlaylists", &url.Values{"username": []string{user}}, "noPlaylists")
			host.MatcherMock.On("MatchSongs", songs, userOption).Return(tracks, nil)

			create := url.Values{}
			create.Set("name", "Generate")
			for _, item := range expected {
				create.Add("songId", item)
			}

			testdata.MockSubsonicResponse(user, "createPlaylist", &create, "createPlaylist")
			host.SubsonicAPIMock.On("Call", mock.Anything).Return(`{"subsonic-response":{"status":"ok","version":"1.16.1","type":"navidrome","serverVersion":"0.60.3","openSubsonic":true}}`, nil)
			err := j.Dispatch()
			Expect(err).To(BeNil())
			host.SubsonicAPIMock.AssertCalled(GinkgoT(), "Call", "/rest/createPlaylist?u=username&"+create.Encode())
		},

			Entry(
				"should accept a single track", 2, 60,
				[]*types.Track{{ID: "1234"}}, []string{"1234"},
			),
			Entry(
				"should reject a track with bad rating", 2, 60,
				[]*types.Track{{ID: "1234", Rating: 1}}, []string{},
			),
			Entry(
				"should reject a track played recently", 2, 60,
				[]*types.Track{{ID: "1234", PlayDate: new(time.Now().Unix())}},
				[]string{},
			),
			Entry(
				"should include a track played a while ago", 2, 60,
				[]*types.Track{{ID: "1234", PlayDate: new(time.Now().Add(-90 * 24 * time.Hour).Unix())}},
				[]string{"1234"},
			),
			Entry(
				"should limit for the same artist", 1, 90, []*types.Track{
					{ID: "1234", Participants: []types.ArtistRef{{ID: "1", Role: "artist"}}},
					{ID: "3456", Participants: []types.ArtistRef{{ID: "1", Role: "artist"}}},
				},
				[]string{"1234"},
			),
			Entry(
				"should allow multiple versions of artist", 0, 60, generateDuplicateArtist(51), strings.Split(strings.Repeat("1", 50), ""),
			),
		)
	})
})
