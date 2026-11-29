//go:build !wasip1

package dispatcher

import (
	"context"
	"errors"
	"listenbrainz-daily-playlist/sleep"
	"listenbrainz-daily-playlist/testdata"
	"os"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	. "github.com/onsi/ginkgo/v2"
	"github.com/stretchr/testify/mock"
)

const (
	emptyUUID   = "00000000-0000-0000-0000-000000000000"
	lbzEndpoint = "https://api.listenbrainz.org/1"
)

var (
	CONNECTION_RESET = errors.New("read tcp 8.8.8.8:60000->142.132.240.1:443: read: connection reset by peer")
	CONTEXT_DEADLINE = errors.New("Get \"https://api.listenbrainz.org/1/user/user/playlists/createdfor\": " + context.DeadlineExceeded.Error())
	mockSleep        = func(d time.Duration) {}
)

func mockUserConfig(path string) {
	f, err := os.ReadFile("testdata/" + path + ".json")
	if err != nil {
		panic(err)
	}
	pdk.PDKMock.On("GetConfig", "users").Return(string(f), true)
}

func setupResponse(request host.HTTPRequest, code int, dataPath string, err error, rateLimited bool) {
	host.HTTPMock.On("Send", request).Return(testdata.MakeLbzResponse(code, dataPath+".json", err, rateLimited))
}

func setupDispatcherTest(jobType JobType) Job {
	job := Job{Username: "username", JobType: jobType}
	oldSleep := sleep.Sleep
	sleep.Sleep = mockSleep

	pdk.ResetMock()
	pdk.PDKMock.Calls = nil
	pdk.PDKMock.ExpectedCalls = nil
	host.HTTPMock.Calls = nil
	host.HTTPMock.ExpectedCalls = nil
	host.TaskMock.Calls = nil
	host.TaskMock.ExpectedCalls = nil
	host.MatcherMock.Calls = nil
	host.MatcherMock.ExpectedCalls = nil
	host.SubsonicAPIMock.Calls = nil
	host.SubsonicAPIMock.ExpectedCalls = nil
	pdk.PDKMock.On("Log", mock.Anything, mock.Anything).Maybe()

	DeferCleanup(func() {
		sleep.Sleep = oldSleep
	})

	return job
}
