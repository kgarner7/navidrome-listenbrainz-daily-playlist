package dispatcher

import (
	"fmt"
	"listenbrainz-daily-playlist/retry"
)

// Dispatches a job.
// The first return value denotes an unrecoverable error (do not retry)
// The second return value is an error that should be reattempted
func (j *Job) Dispatch() *retry.Error {
	switch j.JobType {
	case FetchPatches:
		return j.dispatchSourceFetching()
	case GenerateJams:
		return j.dispatchGenerate()
	case ImportPlaylist:
		return j.dispatchImport()
	case ProcessMissing:
		return j.dispatchMissing()
	default:
		return retry.FatalError(fmt.Sprintf("unexpected job %s", j.JobType))
	}
}
