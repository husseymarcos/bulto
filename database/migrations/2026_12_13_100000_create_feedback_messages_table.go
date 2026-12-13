package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createFeedbackMessagesTable(ctx context.Context) error {
	return schema.Create(ctx, "feedback_messages", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("workspace_id").Nullable().Constrained().NullOnDelete()
		table.Enum("category", "improvement", "question", "bug")
		table.Text("message")
		table.String("page_path").Default("")
		table.String("member_role").Default("")
		table.Timestamps()
	})
}
