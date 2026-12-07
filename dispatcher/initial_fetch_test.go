//go:build !wasip1

package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"listenbrainz-daily-playlist/subsonic"
	"strconv"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
)

var _ = Describe("InitialFetch", func() {
	BeforeEach(func() {
		pdk.ResetMock()
		pdk.PDKMock.Calls = nil
		pdk.PDKMock.ExpectedCalls = nil
		host.KVStoreMock.Calls = nil
		host.KVStoreMock.ExpectedCalls = nil
		host.SubsonicAPIMock.Calls = nil
		host.SubsonicAPIMock.ExpectedCalls = nil
		host.TaskMock.Calls = nil
		host.TaskMock.ExpectedCalls = nil
		pdk.PDKMock.On("Log", mock.Anything, mock.Anything).Maybe()
	})

	ratings := map[int32]bool{int32(0): true, int32(2): true, int32(3): true, int32(4): true, int32(5): true}
	now := func() *time.Time {
		t := time.Now()
		return &t
	}

	DescribeTable("dispatch rules", func(daily *time.Time, weekly *time.Time, generated *time.Time, imported *time.Time, recordMissing bool, log string) {
		mockUserConfig("userConfig.complete")
		pdk.PDKMock.On("GetConfig", "missing").Return(
			fmt.Sprintf(`{"record":%s}`, strconv.FormatBool(recordMissing)), true)
		host.KVStoreMock.On("Get", "missingConfig").Return(nil, false, nil)

		if recordMissing {
			host.KVStoreMock.On("Get", "task").Return([]byte{}, false, nil)
			host.TaskMock.On("Enqueue", "job-queue", []byte(`{"jobType": "process-missing"}`)).Return("1234", nil)
			host.KVStoreMock.On("Set", "task", []byte("1234")).Return(nil)
		}

		now := time.Now()
		playlists := []subsonic.Playlist{}

		var fetchPayload []byte = nil
		var generatePayload []byte = nil
		var importPayload []byte = nil
		var err error

		sources := []source{}

		if daily != nil {
			playlists = append(playlists, subsonic.Playlist{
				Id:      "12",
				Name:    "playlist name",
				Changed: *daily,
			})
		}

		if daily == nil || now.Sub(*daily) > 3*time.Hour {
			sources = append(sources, source{SourcePatch: "daily-jams", PlaylistName: "playlist name"})
		}

		if weekly != nil {
			playlists = append(playlists, subsonic.Playlist{
				Id:      "34",
				Name:    "weekly name",
				Changed: *weekly,
			})
		}

		if weekly == nil || now.Sub(*weekly) > 3*time.Hour {
			sources = append(sources, source{SourcePatch: "weekly-jams", PlaylistName: "weekly name"})
		}

		if len(sources) > 0 {
			j := Job{
				JobType:       FetchPatches,
				Username:      "username",
				LbzUsername:   "lbz username",
				LbzToken:      "1234",
				Ratings:       ratings,
				RecordMissing: recordMissing,
				Patch:         &patchJob{Sources: sources},
			}

			fetchPayload, err = json.Marshal(j)
			Expect(err).To(BeNil())
			host.TaskMock.On("Enqueue", "job-queue", fetchPayload).Return("", nil)
		}

		if generated != nil {
			playlists = append(playlists, subsonic.Playlist{
				Id:      "56",
				Name:    "Generated Daily Jams",
				Changed: *generated,
			})
		}

		if generated == nil || now.Sub(*generated) > 3*time.Hour {
			j := Job{
				JobType:       GenerateJams,
				Username:      "username",
				LbzUsername:   "lbz username",
				LbzToken:      "1234",
				Ratings:       ratings,
				RecordMissing: recordMissing,

				Generate: &generationJob{
					Name:        "Generated Daily Jams",
					TrackAge:    60,
					ArtistLimit: 15,
				},
			}

			generatePayload, err = json.Marshal(j)
			Expect(err).To(BeNil())
			host.TaskMock.On("Enqueue", "job-queue", generatePayload).Return("", nil)
		}

		if imported != nil {
			playlists = append(playlists, subsonic.Playlist{
				Id:      "56",
				Name:    "1234",
				Changed: *imported,
			})
		}

		if imported == nil || now.Sub(*imported) > 3*time.Hour {
			j := Job{
				JobType:       ImportPlaylist,
				Username:      "username",
				LbzUsername:   "lbz username",
				LbzToken:      "1234",
				Ratings:       ratings,
				RecordMissing: recordMissing,

				Import: &importJob{Name: "1234", LbzId: "0"},
			}

			importPayload, err = json.Marshal(j)
			Expect(err).To(BeNil())
			host.TaskMock.On("Enqueue", "job-queue", importPayload).Return("", nil)
		}

		resp := subsonic.JsonWrapper{
			Subsonic: subsonic.Subsonic{
				Status:    "ok",
				Playlists: &subsonic.Playlists{Playlist: playlists},
			},
		}

		payload, err := json.Marshal(resp)
		Expect(err).To(BeNil())
		host.SubsonicAPIMock.On("Call", "/rest/getPlaylists?u=username&username=username").Return(string(payload), nil)

		err = InitialFetch()
		Expect(err).To(BeNil())

		if fetchPayload != nil {
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", fetchPayload)
		}

		if generatePayload != nil {
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", generatePayload)
		}
		if importPayload != nil {
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", importPayload)
		}

		pdk.PDKMock.AssertCalled(GinkgoT(), "GetConfig", "users")
		pdk.PDKMock.AssertCalled(GinkgoT(), "Log", pdk.LogInfo, log)

		if recordMissing {
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", []byte(`{"jobType": "process-missing"}`))
		}
	},
		Entry(
			"no playlists exist", nil, nil, nil, nil, false,
			"Missing or outdated playlists, fetching on initial sync. Missing: [User: `username`, Source: `playlist name` User: `username`, Source: `weekly name` User: `username`, Source: `Generated Daily Jams` User: `username`, Source: `1234`], Outdated: []",
		),
		Entry(
			"playlists exist but are all old", &time.Time{}, &time.Time{}, &time.Time{}, &time.Time{}, false,
			"Missing or outdated playlists, fetching on initial sync. Missing: [], Outdated: [User: `username`, Source: `playlist name` User: `username`, Source: `weekly name` User: `username`, Source: `Generated Daily Jams` User: `username`, Source: `1234`]",
		),
		Entry(
			"all playlists are recent", now(), now(), now(), now(), false,
			"No missing/outdated playlists, not fetching",
		),
		Entry(
			"imports with at least one source present", nil, now(), now(), &time.Time{}, false,
			"Missing or outdated playlists, fetching on initial sync. Missing: [User: `username`, Source: `playlist name`], Outdated: [User: `username`, Source: `1234`]",
		),
		Entry(
			"no playlists exist, record missing items", nil, nil, nil, nil, true,
			"Missing or outdated playlists, fetching on initial sync. Missing: [User: `username`, Source: `playlist name` User: `username`, Source: `weekly name` User: `username`, Source: `Generated Daily Jams` User: `username`, Source: `1234`], Outdated: []",
		),
	)

	Describe("record missing errors", func() {
		baseConfig := `{"record":true,"json":true,"rss":true}`

		BeforeEach(func() {
			pdk.PDKMock.On("GetConfig", "users").Return("[]", true)
			pdk.PDKMock.On("GetConfig", "missing").Return(baseConfig, true)
			host.KVStoreMock.On("Get", "task").Return([]byte{}, false, nil)
		})

		It("should be clean if an error occurred retrieving missing key", func() {
			host.KVStoreMock.On("Get", "missingConfig").Return(nil, false, errors.New("nope"))
			err := InitialFetch()
			Expect(err).ToNot(HaveOccurred())
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "missingConfig")
			Expect(host.KVStoreMock.Calls).To(HaveLen(1))
			Expect(host.TaskMock.Calls).To(BeEmpty())
		})

		It("should be clean if missing key does not exist", func() {
			host.KVStoreMock.On("Get", "missingConfig").Return(nil, false, nil)
			host.TaskMock.On("Enqueue", "job-queue", []byte(`{"jobType": "process-missing"}`)).Return("1234", nil)
			host.KVStoreMock.On("Set", "task", []byte("1234")).Return(nil)
			err := InitialFetch()
			Expect(err).ToNot(HaveOccurred())
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "missingConfig")
			Expect(host.KVStoreMock.Calls).To(HaveLen(3))
			Expect(host.TaskMock.Calls).To(HaveLen(1))
		})

		It("should be not dispatch if the current config is identical", func() {
			host.KVStoreMock.On("Get", "missingConfig").Return([]byte(baseConfig), true, nil)
			err := InitialFetch()
			Expect(err).ToNot(HaveOccurred())
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "missingConfig")
			Expect(host.KVStoreMock.Calls).To(HaveLen(1))
			Expect(host.TaskMock.Calls).To(HaveLen(0))
		})

		It("should attempt to delete malformed existing key", func() {
			host.KVStoreMock.On("Get", "missingConfig").Return([]byte("{"), true, nil)
			host.KVStoreMock.On("Delete", "missingConfig").Return(nil)
			err := InitialFetch()
			Expect(err).ToNot(HaveOccurred())
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "missingConfig")
			host.KVStoreMock.AssertCalled(GinkgoT(), "Delete", "missingConfig")
			Expect(host.KVStoreMock.Calls).To(HaveLen(2))
			Expect(host.TaskMock.Calls).To(BeEmpty())
		})

		It("should not panic if failing to delete malformed existing key", func() {
			host.KVStoreMock.On("Get", "missingConfig").Return([]byte("{"), true, nil)
			host.KVStoreMock.On("Delete", "missingConfig").Return(errors.New("nope"))
			err := InitialFetch()
			Expect(err).ToNot(HaveOccurred())
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "missingConfig")
			host.KVStoreMock.AssertCalled(GinkgoT(), "Delete", "missingConfig")
			Expect(host.KVStoreMock.Calls).To(HaveLen(2))
			Expect(host.TaskMock.Calls).To(BeEmpty())
		})

		It("should not enqueue task if config is identical", func() {
			host.KVStoreMock.On("Get", "missingConfig").Return([]byte(baseConfig), true, nil)
			err := InitialFetch()
			Expect(err).ToNot(HaveOccurred())
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "missingConfig")
			Expect(host.KVStoreMock.Calls).To(HaveLen(1))
			Expect(host.TaskMock.Calls).To(BeEmpty())
		})

		DescribeTable("dispatch task on format change", func(json bool) {
			payload := fmt.Sprintf(`{"record":true,"json":%s,"rss":%s}`, strconv.FormatBool(json), strconv.FormatBool(!json))

			host.KVStoreMock.On("Get", "missingConfig").Return([]byte(payload), true, nil)
			host.TaskMock.On("Enqueue", "job-queue", []byte(`{"jobType": "process-missing"}`)).Return("1234", nil)
			host.KVStoreMock.On("Set", "task", []byte("1234")).Return(nil)
			err := InitialFetch()
			Expect(err).ToNot(HaveOccurred())
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "missingConfig")
			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "task")
			host.KVStoreMock.AssertCalled(GinkgoT(), "Set", "task", []byte("1234"))
			Expect(host.KVStoreMock.Calls).To(HaveLen(3))
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", []byte(`{"jobType": "process-missing"}`))
			Expect(host.TaskMock.Calls).To(HaveLen(1))
		},
			Entry("json", true),
			Entry("rss", true),
		)
	})
})

var _ = Describe("parseRatings", func() {
	It("should gracefully handle nil", func() {
		ratings := parseRatings(nil)
		Expect(ratings).To(Equal(map[int32]bool{0: true, 1: true, 2: true, 3: true, 4: true, 5: true}))
	})

	It("should parse all rating levels", func() {
		ratings := parseRatings([]string{"0", "1", "2", "3", "4", "5"})
		Expect(ratings).To(Equal(map[int32]bool{0: true, 1: true, 2: true, 3: true, 4: true, 5: true}))
	})

	It("should exclude ratings when asked", func() {
		ratings := parseRatings([]string{"0", "2", "3", "4", "5"})
		Expect(ratings).To(Equal(map[int32]bool{0: true, 2: true, 3: true, 4: true, 5: true}))
	})

	It("should exclude other ratings when asked", func() {
		ratings := parseRatings([]string{"1"})
		Expect(ratings).To(Equal(map[int32]bool{1: true}))
	})

	It("should allow duplicate ratings", func() {
		ratings := parseRatings([]string{"1", "1", "5"})
		Expect(ratings).To(Equal(map[int32]bool{1: true, 5: true}))
	})

	It("should ignore invalid rating values", func() {
		ratings := parseRatings([]string{"1", "1", "5", "6", "-1", "bad"})
		Expect(ratings).To(Equal(map[int32]bool{1: true, 5: true}))
	})
})
