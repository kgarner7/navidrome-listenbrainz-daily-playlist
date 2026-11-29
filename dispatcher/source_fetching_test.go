//go:build !wasip1

package dispatcher

import (
	"encoding/json"
	"errors"
	"listenbrainz-daily-playlist/retry"
	"listenbrainz-daily-playlist/testdata"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("dispatchSourceFetching", func() {
	const URL = lbzEndpoint + "/user/test/playlists/createdfor"

	var job Job

	BeforeEach(func() {
		job = setupDispatcherTest(FetchPatches)
	})

	It("should error if patch is missing", func() {
		err := job.Dispatch()
		Expect(err).To(Equal(retry.FatalError("attempting to dispatch patch fetch without patch")))
	})

	It("should fail if LBZ response is bad", func() {
		job.LbzUsername = "a"
		job.Patch = &patchJob{Sources: []source{{SourcePatch: "daily-jams", PlaylistName: "daily-jams"}}}

		url := lbzEndpoint + "/user/a/playlists/createdfor"
		request := testdata.MakeLbzRequest(url, "", nil)
		setupResponse(request, 404, "createdFor.noUser", nil, false)
		err := job.Dispatch()
		Expect(err).To(Equal(retry.FatalError("ListenBrainz HTTP Error. Code: 404, Error: Cannot find user: a")))
	})

	DescribeTable("should issue a retry if present", func(recoverable error) {
		job.LbzUsername = "a"
		job.Patch = &patchJob{Sources: []source{{SourcePatch: "daily-jams", PlaylistName: "daily-jams"}}}

		url := lbzEndpoint + "/user/a/playlists/createdfor"
		request := testdata.MakeLbzRequest(url, "", nil)
		setupResponse(request, 0, "", recoverable, false)
		err := job.Dispatch()
		Expect(err).To(Equal(retry.TempError(recoverable)))
	},
		Entry("connection reset", CONNECTION_RESET),
		Entry("context deadline", CONTEXT_DEADLINE),
	)

	It("should error if no playlist found", func() {
		job.LbzUsername = "test"
		job.Patch = &patchJob{Sources: []source{{SourcePatch: "daily-jams", PlaylistName: "daily-jams"}}}

		request := testdata.MakeLbzRequest(URL, "", nil)
		setupResponse(request, 200, "createdFor.success", nil, false)
		err := job.Dispatch()

		Expect(err).ToNot(BeNil())
		Expect(err.Retryable).To(BeFalse())
		Expect(err.Error.Error()).To(Equal("no playlist for ListenBrainz user `test` found with algorithm/source patch `daily-jams`"))

		Expect(host.TaskMock.Calls).To(BeNil())
	})

	It("should find real playlist, retry on enqueue error", func() {
		job.LbzUsername = "test"
		job.Patch = &patchJob{Sources: []source{{SourcePatch: "weekly-exploration", PlaylistName: "daily-jams"}}}

		request := testdata.MakeLbzRequest(URL, "", nil)
		setupResponse(request, 200, "createdFor.success", nil, false)

		dispatched := Job{
			JobType:     ImportPlaylist,
			Username:    "username",
			LbzUsername: "test",
			Import: &importJob{
				Name:  "daily-jams",
				LbzId: emptyUUID,
			},
		}

		dispatchPayload, marshalErr := json.Marshal(dispatched)
		Expect(marshalErr).To(BeNil())
		host.TaskMock.On("Enqueue", "job-queue", dispatchPayload).Return("", errors.New("nope"))

		err := job.Dispatch()
		Expect(err).To(Equal(retry.TempError(errors.New("nope"))))
		Expect(host.TaskMock.Calls).To(HaveLen(1))
	})

	It("should find real playlist, succeed on shipping task, full job", func() {
		job.LbzUsername = "test"
		job.Patch = &patchJob{Sources: []source{
			{SourcePatch: "weekly-exploration", PlaylistName: "weekly exploration"},
			{SourcePatch: "daily-jams", PlaylistName: "daily jams"},
		}}
		job.LbzToken = "1234"
		job.Ratings = map[int32]bool{int32(5): true}

		url := lbzEndpoint + "/user/test/playlists/createdfor"
		request := testdata.MakeLbzRequest(url, "1234", nil)
		setupResponse(request, 200, "createdFor.success", nil, false)

		dispatched := Job{
			JobType:     ImportPlaylist,
			Username:    "username",
			LbzUsername: "test",
			LbzToken:    "1234",
			Ratings:     map[int32]bool{int32(5): true},
			Import: &importJob{
				Name:  "weekly exploration",
				LbzId: emptyUUID,
			},
		}

		dispatchPayload, marshalErr := json.Marshal(dispatched)
		Expect(marshalErr).To(BeNil())
		host.TaskMock.On("Enqueue", "job-queue", dispatchPayload).Return("", nil)

		err := job.Dispatch()
		Expect(err).ToNot(BeNil())
		Expect(err.Retryable).To(BeFalse())
		Expect(err.Error.Error()).To(Equal("no playlist for ListenBrainz user `test` found with algorithm/source patch `daily-jams`"))
		Expect(host.TaskMock.Calls).To(HaveLen(1))
	})
})
