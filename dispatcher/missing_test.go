//go:build !wasip1

package dispatcher

import (
	"encoding/json"
	"errors"
	"listenbrainz-daily-playlist/listenbrainz"
	"listenbrainz-daily-playlist/retry"
	"os"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
)

var _ = Describe("dispatch", func() {
	missingJob := []byte(`{"jobType": "process-missing"}`)

	BeforeEach(func() {
		pdk.ResetMock()
		pdk.PDKMock.Calls = nil
		pdk.PDKMock.ExpectedCalls = nil
		host.KVStoreMock.Calls = nil
		host.KVStoreMock.ExpectedCalls = nil
		host.TaskMock.Calls = nil
		host.TaskMock.ExpectedCalls = nil
		pdk.PDKMock.On("Log", mock.Anything, mock.Anything).Maybe()
	})

	Describe("record", func() {
		It("should be a noop if nothing is sent", func() {
			err := record(nil, nil)
			Expect(err).ToNot(HaveOccurred())

			host.KVStoreMock.AssertNumberOfCalls(GinkgoT(), "Set", 0)
			host.KVStoreMock.AssertNumberOfCalls(GinkgoT(), "Get", 0)
			host.TaskMock.AssertNumberOfCalls(GinkgoT(), "Enqueue", 0)
			host.TaskMock.AssertNumberOfCalls(GinkgoT(), "Cancel", 0)
		})

		It("should record multiple resolved and missing items, no existing task", func() {
			found := []string{"1", "2", "4"}
			missing := []string{"3", "7"}

			for _, key := range found {
				host.KVStoreMock.On("Delete", "p:"+key).Return(nil)
				host.KVStoreMock.On("Delete", "r:"+key).Return(nil)
			}

			for _, key := range missing {
				host.KVStoreMock.On("Has", "r:"+key).Return(false, nil)
				host.KVStoreMock.On("Set", "p:"+key, []byte{}).Return(nil)
			}

			host.KVStoreMock.On("Get", "task").Return(nil, false, nil)
			host.TaskMock.On("Enqueue", "job-queue", missingJob).Return("1234", nil)
			host.KVStoreMock.On("Set", "task", []byte("1234")).Return(nil)

			err := record(found, missing)
			Expect(err).ToNot(HaveOccurred())

			for _, key := range found {
				host.KVStoreMock.AssertCalled(GinkgoT(), "Delete", "p:"+key)
				host.KVStoreMock.AssertCalled(GinkgoT(), "Delete", "r:"+key)
			}

			for _, key := range missing {
				host.KVStoreMock.AssertCalled(GinkgoT(), "Has", "r:"+key)
				host.KVStoreMock.AssertCalled(GinkgoT(), "Set", "p:"+key, []byte{})
			}

			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "task")
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", missingJob)
			host.KVStoreMock.AssertCalled(GinkgoT(), "Set", "task", []byte("1234"))
			host.TaskMock.AssertNumberOfCalls(GinkgoT(), "Cancel", 0)
			Expect(host.KVStoreMock.Calls).To(HaveLen(12))
			Expect(host.TaskMock.Calls).To(HaveLen(1))
		})

		It("should record multiple resolved and missing items, existing task, some resolved tasks", func() {
			found := []string{"1", "2", "4"}
			missing := []string{"3", "7"}
			resolved := []bool{true, false}

			for _, key := range found {
				host.KVStoreMock.On("Delete", "p:"+key).Return(nil)
				host.KVStoreMock.On("Delete", "r:"+key).Return(nil)
			}

			for idx, key := range missing {
				exists := resolved[idx]
				host.KVStoreMock.On("Has", "r:"+key).Return(exists, nil)
				host.KVStoreMock.On("Set", "p:"+key, []byte{}).Return(nil)
			}

			host.KVStoreMock.On("Get", "task").Return([]byte("3457"), true, nil)
			host.TaskMock.On("Cancel", "3457").Return(nil)
			host.TaskMock.On("Enqueue", "job-queue", missingJob).Return("1234", nil)
			host.KVStoreMock.On("Set", "task", []byte("1234")).Return(nil)

			err := record(found, missing)
			Expect(err).ToNot(HaveOccurred())

			for _, key := range found {
				host.KVStoreMock.AssertCalled(GinkgoT(), "Delete", "p:"+key)
				host.KVStoreMock.AssertCalled(GinkgoT(), "Delete", "r:"+key)
			}

			for idx, key := range missing {
				host.KVStoreMock.AssertCalled(GinkgoT(), "Has", "r:"+key)
				if resolved[idx] {
					host.KVStoreMock.AssertNotCalled(GinkgoT(), "Set", "p:"+key, []byte{})
				} else {
					host.KVStoreMock.AssertCalled(GinkgoT(), "Set", "p:"+key, []byte{})
				}
			}

			host.KVStoreMock.AssertCalled(GinkgoT(), "Get", "task")
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", missingJob)
			host.TaskMock.AssertCalled(GinkgoT(), "Cancel", "3457")
			host.KVStoreMock.AssertCalled(GinkgoT(), "Set", "task", []byte("1234"))
			Expect(host.KVStoreMock.Calls).To(HaveLen(11))
			Expect(host.TaskMock.Calls).To(HaveLen(2))
		})

		It("should short-circuit if all missing items are already resolved", func() {
			host.KVStoreMock.On("Has", "r:1").Return(true, nil)
			err := record(nil, []string{"1"})
			Expect(err).ToNot(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(1))
			Expect(host.TaskMock.Calls).To(HaveLen(0))
		})

		It("should error if unable to delete pending key", func() {
			host.KVStoreMock.On("Delete", "p:1").Return(errors.New("nope"))
			err := record([]string{"1"}, nil)
			Expect(err).To(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(1))
			Expect(host.TaskMock.Calls).To(HaveLen(0))
		})

		It("should error if unable to delete resolved key", func() {
			host.KVStoreMock.On("Delete", "p:1").Return(nil)
			host.KVStoreMock.On("Delete", "r:1").Return(errors.New("nope"))
			err := record([]string{"1"}, nil)
			Expect(err).To(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(2))
			Expect(host.TaskMock.Calls).To(HaveLen(0))
		})

		It("should error if unable to verify if pending item is resolved with delete key", func() {
			host.KVStoreMock.On("Delete", "p:2").Return(nil)
			host.KVStoreMock.On("Delete", "r:2").Return(nil)
			host.KVStoreMock.On("Has", "r:1").Return(false, errors.New("nope"))

			err := record([]string{"2"}, []string{"1"})
			Expect(err).To(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(3))
			Expect(host.TaskMock.Calls).To(HaveLen(0))
		})

		It("should error if unable to set pending item with delete key", func() {
			host.KVStoreMock.On("Delete", "p:2").Return(nil)
			host.KVStoreMock.On("Delete", "r:2").Return(nil)
			host.KVStoreMock.On("Has", "r:1").Return(false, nil)
			host.KVStoreMock.On("Set", "p:1", []byte{}).Return(errors.New("nope"))
			err := record([]string{"2"}, []string{"1"})
			Expect(err).To(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(4))
			Expect(host.TaskMock.Calls).To(HaveLen(0))
		})

		It("should error if unable to get existing task", func() {
			host.KVStoreMock.On("Delete", "p:2").Return(nil)
			host.KVStoreMock.On("Delete", "r:2").Return(nil)
			host.KVStoreMock.On("Has", "r:1").Return(false, nil)
			host.KVStoreMock.On("Set", "p:1", []byte{}).Return(nil)
			host.KVStoreMock.On("Get", "task").Return(nil, false, errors.New("nope"))
			err := record([]string{"2"}, []string{"1"})
			Expect(err).To(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(5))
			Expect(host.TaskMock.Calls).To(HaveLen(0))
		})

		It("should error if unable to enqueue task, but just log if unable to cancel task", func() {
			host.KVStoreMock.On("Delete", "p:2").Return(nil)
			host.KVStoreMock.On("Delete", "r:2").Return(nil)
			host.KVStoreMock.On("Has", "r:1").Return(false, nil)
			host.KVStoreMock.On("Set", "p:1", []byte{}).Return(nil)
			host.KVStoreMock.On("Get", "task").Return([]byte("1234"), true, nil)
			host.TaskMock.On("Cancel", "1234").Return(errors.New("nope"))
			host.TaskMock.On("Enqueue", "job-queue", missingJob).Return("", errors.New("nope"))
			err := record([]string{"2"}, []string{"1"})
			Expect(err).To(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(5))
			Expect(host.TaskMock.Calls).To(HaveLen(2))
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", missingJob)
			host.TaskMock.AssertCalled(GinkgoT(), "Cancel", "1234")
		})

		It("should error if unable to store task id", func() {
			host.KVStoreMock.On("Delete", "p:2").Return(nil)
			host.KVStoreMock.On("Delete", "r:2").Return(nil)
			host.KVStoreMock.On("Has", "r:1").Return(false, nil)
			host.KVStoreMock.On("Set", "p:1", []byte{}).Return(nil)
			host.KVStoreMock.On("Get", "task").Return([]byte(""), false, nil)
			host.TaskMock.On("Enqueue", "job-queue", missingJob).Return("3333", nil)
			host.KVStoreMock.On("Set", "task", []byte("3333")).Return(errors.New("nope"))
			err := record([]string{"2"}, []string{"1"})
			Expect(err).To(HaveOccurred())
			Expect(host.KVStoreMock.Calls).To(HaveLen(6))
			Expect(host.TaskMock.Calls).To(HaveLen(1))
			host.TaskMock.AssertCalled(GinkgoT(), "Enqueue", "job-queue", missingJob)
		})
	})

	Describe("convertLbzMetadataToRecording", func() {
		It("should handle a single artist with urls", func() {
			f, err := os.ReadFile("../testdata/listenbrainz/lookupMetadata.success.json")
			Expect(err).ToNot(HaveOccurred())

			payload := map[string]listenbrainz.LbzMetadataLookup{}
			err = json.Unmarshal(f, &payload)
			Expect(err).ToNot(HaveOccurred())

			converted := lbzToCachedRecording("9980309d-3480-4e7e-89ce-fce971a452be", payload["9980309d-3480-4e7e-89ce-fce971a452be"])
			Expect(converted).To(Equal(CollapsedRecording{
				Album:     "Miracle Milk",
				AlbumMbid: "38a8f6e1-0e34-4418-a89d-78240a367408",
				Artist:    "Mili",
				Artists: []artist{
					{
						MBID: "d2a92ee2-27ce-4e71-bfc5-12e34fe8ef56",
						Name: "Mili",
					},
				},
				FirstDate: "2016-10-12",
				ISRSs:     []string{"TCJPE1657482"},
				Length:    211912,
				MBID:      "9980309d-3480-4e7e-89ce-fce971a452be",
				Name:      "world.execute(me);",
				URLS: []collapsedUrl{
					{
						Types: []string{"free streaming"},
						URL:   "https://www.youtube.com/watch?v=VpJTdoqGFY4",
					},
				},
			}))

			marshalled, err := os.ReadFile("testdata/successfulConvert.singleArtist.json")
			Expect(err).ToNot(HaveOccurred())

			data, err := json.Marshal(converted)
			Expect(err).To(BeNil())
			Expect(data).To(Equal(marshalled))

		})

		It("should handle multiple artists", func() {
			f, err := os.ReadFile("../testdata/listenbrainz/lookupMetadata.multiple-artists.json")
			Expect(err).ToNot(HaveOccurred())

			payload := map[string]listenbrainz.LbzMetadataLookup{}
			err = json.Unmarshal(f, &payload)
			Expect(err).ToNot(HaveOccurred())

			converted := lbzToCachedRecording("32bf681c-0c4b-4eac-a6cb-b2cc3b0eb7cc", payload["32bf681c-0c4b-4eac-a6cb-b2cc3b0eb7cc"])
			Expect(converted).To(Equal(CollapsedRecording{
				Album:     "The Ribbon (Alan Wake II Song)",
				AlbumMbid: "07a4f9b2-4399-4e43-be1c-e18565861b9c",
				Artist:    "The Stupendium feat. Cami-Cat",
				Artists: []artist{
					{
						MBID: "1c26c1d5-ec2d-427c-874c-c647c1f67276",
						Name: "The Stupendium",
					},
					{
						MBID: "d6639d90-a0bd-4f9d-84ac-2453528e28ee",
						Name: "Cami-Cat",
					},
				},
				FirstDate: "2023-11-03",
				ISRSs:     nil,
				Length:    413849,
				MBID:      "32bf681c-0c4b-4eac-a6cb-b2cc3b0eb7cc",
				Name:      "The Ribbon",
				URLS:      []collapsedUrl{},
			}))

			marshalled, err := os.ReadFile("testdata/successfulConvert.multipleArtists.json")
			Expect(err).ToNot(HaveOccurred())

			data, err := json.Marshal(converted)
			Expect(err).To(BeNil())
			Expect(data).To(Equal(marshalled))
		})

		It("should handle multiple urls", func() {
			f, err := os.ReadFile("../testdata/listenbrainz/lookupMetadata.multiple-types.json")
			Expect(err).ToNot(HaveOccurred())

			payload := map[string]listenbrainz.LbzMetadataLookup{}
			err = json.Unmarshal(f, &payload)
			Expect(err).ToNot(HaveOccurred())

			converted := lbzToCachedRecording("9980309d-3480-4e7e-89ce-fce971a452be", payload["9980309d-3480-4e7e-89ce-fce971a452be"])
			Expect(converted).To(Equal(CollapsedRecording{
				Album:     "Miracle Milk",
				AlbumMbid: "38a8f6e1-0e34-4418-a89d-78240a367408",
				Artist:    "Mili",
				Artists: []artist{
					{
						MBID: "d2a92ee2-27ce-4e71-bfc5-12e34fe8ef56",
						Name: "Mili",
					},
				},
				FirstDate: "2016-10-12",
				ISRSs:     []string{"TCJPE1657482"},
				Length:    211912,
				MBID:      "9980309d-3480-4e7e-89ce-fce971a452be",
				Name:      "world.execute(me);",
				URLS: []collapsedUrl{
					{
						Types: []string{"free streaming", "this isn't real but live with it type"},
						URL:   "https://www.youtube.com/watch?v=VpJTdoqGFY4",
					},
				},
			}))

			marshalled, err := os.ReadFile("testdata/successfulConvert.singleArtistMultipleUrl.json")
			Expect(err).ToNot(HaveOccurred())

			data, err := json.Marshal(converted)
			Expect(err).To(BeNil())
			Expect(data).To(Equal(marshalled))
		})
	})

	Describe("dispatch", func() {
		job := Job{JobType: ProcessMissing}

		Describe("errors", func() {
			It("should fail if unable to get pending keys", func() {
				host.KVStoreMock.On("Delete", "task").Return(errors.New("error 1"))
				host.KVStoreMock.On("List", "p:").Return(nil, errors.New("error 2"))
				err := job.Dispatch()
				Expect(err).To(Equal(retry.FatalError("error 2")))
			})
		})
	})
})
