//go:build !wasip1

package queue

import (
	"errors"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/stretchr/testify/mock"
)

var _ = Describe("Queue", func() {
	BeforeEach(func() {
		pdk.ResetMock()
		pdk.PDKMock.Calls = nil
		pdk.PDKMock.ExpectedCalls = nil
		host.TaskMock.Calls = nil
		host.TaskMock.ExpectedCalls = nil
		pdk.PDKMock.On("Log", mock.Anything, mock.Anything).Maybe()
	})

	Describe("CreatePlaylistQueue", func() {
		createConfig := func(delaySec int64) host.QueueConfig {
			return host.QueueConfig{
				Concurrency: 1,
				MaxRetries:  5,
				RetentionMs: 60_000,
				BackoffMs:   5000 * delaySec,
				DelayMs:     1000 * delaySec,
			}
		}

		DescribeTable("config errors", func(value, errorMsg string) {
			pdk.PDKMock.On("GetConfig", "taskTime").Return(value, true)
			err := CreatePlaylistQueue()
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(errorMsg))
			pdk.PDKMock.AssertCalled(GinkgoT(), "GetConfig", "taskTime")
		},
			Entry("invalid type", "false", "invalid minimum time between jobs (seconds) false: "),
			Entry("Value too small", "9", "Minimum time between jobs (seconds) must be at least 10 seconds. Provided: 9"),
			Entry("Value negative", "-1", "Minimum time between jobs (seconds) must be at least 10 seconds. Provided: -1"),
		)

		DescribeTable("create queue", func(timeStr string, expectedTimeSec int64) {
			conf := createConfig(expectedTimeSec)
			pdk.PDKMock.On("GetConfig", "taskTime").Return(timeStr, timeStr != "")
			host.TaskMock.On("CreateQueue", "job-queue", conf).Return(nil)
			err := CreatePlaylistQueue()
			Expect(err).ToNot(HaveOccurred())

			pdk.PDKMock.AssertCalled(GinkgoT(), "GetConfig", "taskTime")
			host.TaskMock.AssertCalled(GinkgoT(), "CreateQueue", "job-queue", conf)
		},
			Entry("Default config", "", int64(30)),
			Entry("Minimum value", "10", int64(10)),
			Entry("Longer value", "60", int64(60)),
		)

		It("should error if queue creation fails", func() {
			conf := createConfig(30)
			pdk.PDKMock.On("GetConfig", "taskTime").Return("", false)
			host.TaskMock.On("CreateQueue", "job-queue", conf).Return(errors.New("nope"))
			err := CreatePlaylistQueue()
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("nope"))
		})
	})

	Describe("ClearQueue", func() {
		It("should successfully clear queue", func() {
			host.TaskMock.On("ClearQueue", "job-queue").Return(int64(1), nil)
			ClearPlaylistQueue()
			host.TaskMock.AssertCalled(GinkgoT(), "ClearQueue", "job-queue")
			pdk.PDKMock.AssertCalled(GinkgoT(), "Log", pdk.LogInfo, "Removed 1 job(s) from task queue")
		})

		It("should ignore clear error but log in error", func() {
			host.TaskMock.On("ClearQueue", "job-queue").Return(int64(0), errors.New("Error"))
			ClearPlaylistQueue()
			host.TaskMock.AssertCalled(GinkgoT(), "ClearQueue", "job-queue")
			pdk.PDKMock.AssertCalled(GinkgoT(), "Log", pdk.LogError, "Failed to clear task queue: Error")
		})
	})
})
