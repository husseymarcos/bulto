package jobs_test

import (
	"reflect"
	"slices"
	"testing"

	"app/jobs"
)

// queuedNames is the name every registered job is stored under in the jobs
// table. A queued row whose name no longer matches a registered job never
// runs, so moving or renaming a job type must keep its old name, usually with
// a JobName method. Add a new job here; never change an existing entry.
var queuedNames = []string{
	"app/jobs.ImportCatalog",
	"app/jobs.OptimizeProductImage",
}

func TestRegisteredJobNamesAreStable(t *testing.T) {
	var got []string
	for _, job := range jobs.All {
		got = append(got, queueName(job))
	}
	slices.Sort(got)

	want := slices.Clone(queuedNames)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("registered job names changed\n got: %v\nwant: %v\nkeep a moved job's old name with a JobName method", got, want)
	}
}

// queueName mirrors go.laravel.com/queue: a JobName method wins, otherwise the
// type's package path and name.
func queueName(job any) string {
	if named, ok := job.(interface{ JobName() string }); ok {
		return named.JobName()
	}
	typ := reflect.TypeOf(job)
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return typ.PkgPath() + "." + typ.Name()
}
