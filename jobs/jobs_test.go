package jobs_test

import (
	"testing"

	"app/jobs"
)

func TestEveryJobHasAPinnedQueueName(t *testing.T) {
	want := map[string]bool{
		"import-catalog":         true,
		"optimize-product-image": true,
	}
	for _, job := range jobs.All {
		named, ok := job.(interface{ JobName() string })
		if !ok {
			t.Errorf("%T has no JobName, so its queue name follows its Go package path", job)
			continue
		}
		if !want[named.JobName()] {
			t.Errorf("%T is queued as %q, which is not a pinned name: queued jobs stored under the old name would never run", job, named.JobName())
			continue
		}
		delete(want, named.JobName())
	}
	for name := range want {
		t.Errorf("no job is queued as pinned name %q", name)
	}
}
