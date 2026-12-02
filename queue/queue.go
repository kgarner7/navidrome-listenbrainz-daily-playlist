package queue

import (
	"fmt"
	"strconv"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
)

const (
	LbzQueueName = "job-queue"
)

func CreatePlaylistQueue() error {

	var taskTimeMs int64
	taskTime, ok := pdk.GetConfig("taskTime")

	if !ok {
		taskTimeMs = 30_000
	} else {
		timeInt, err := strconv.Atoi(taskTime)
		if err != nil {
			return fmt.Errorf("invalid minimum time between jobs (seconds) %s: %v", taskTime, err)
		}

		if timeInt < 10 {
			return fmt.Errorf("Minimum time between jobs (seconds) must be at least 10 seconds. Provided: %d", timeInt)
		}

		taskTimeMs = int64(1000 * timeInt)
	}

	return host.TaskCreateQueue(LbzQueueName, host.QueueConfig{
		Concurrency: 1,
		MaxRetries:  5,
		RetentionMs: 60_000,
		BackoffMs:   5 * taskTimeMs,
		DelayMs:     taskTimeMs,
	})
}

func ClearPlaylistQueue() {
	count, err := host.TaskClearQueue(LbzQueueName)
	if err != nil {
		pdk.Log(pdk.LogError, "Failed to clear task queue: "+err.Error())
	} else if count > 0 {
		pdk.Log(pdk.LogInfo, fmt.Sprintf("Removed %d job(s) from task queue", count))
	}
}
