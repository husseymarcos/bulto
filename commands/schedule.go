package commands

import (
	"context"

	"go.laravel.com/schedule"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()
	// Does nothing once every old photo has its smaller thumbnails.
	s.Command("photos:resize").Daily()
}
