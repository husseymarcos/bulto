// Package workspacelogo owns the company logo lifecycle: storing an
// upload on the public disk and recording its path on the workspace,
// replacing or removing the file cleanly after commit, and resolving
// the public URL buyers and admins see.
package workspacelogo

import (
	"context"
	"fmt"
	"io"
	"os"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/str"
	"go.laravel.com/web"

	"app/models"
)

// Upload is the part of web.Upload that Replace needs: a readable temp
// file and its detected extension. *web.Upload satisfies it.
type Upload interface {
	Open() (*os.File, error)
	Extension() string
}

var _ Upload = (*web.Upload)(nil)

const maxUploadBytes = 10 << 20

// URL resolves the public URL for a workspace's logo path, or nil when
// the workspace has no logo.
func URL(ctx context.Context, logoPath *string) (*string, error) {
	if logoPath == nil || *logoPath == "" {
		return nil, nil
	}
	u, err := storage.Use("public").URL(ctx, *logoPath)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// Replace stores an uploaded logo for workspace and updates
// workspaces.logo_path. The file is written to the public disk — and any
// previous logo file deleted — only after the surrounding transaction
// commits. If writing the new file fails after commit, logo_path is
// restored to its previous value.
func Replace(ctx context.Context, workspace models.Workspace, upload Upload) (string, error) {
	data, err := readUpload(upload)
	if err != nil {
		return "", err
	}
	name := str.Random(40)
	if extension := upload.Extension(); extension != "" {
		name += "." + extension
	}
	storagePath := fmt.Sprintf("logos/%d/%s", workspace.ID, name)
	disk := storage.Use("public")
	workspaceID := workspace.ID

	return db.TransactionValue(ctx, func(tx context.Context) (string, error) {
		current, err := model.Find[models.Workspace](tx, workspaceID)
		if err != nil {
			return "", err
		}
		previousPath := ""
		var previousValue *string
		if current.LogoPath != nil && *current.LogoPath != "" {
			previousPath = *current.LogoPath
			p := previousPath
			previousValue = &p
		}

		if err := model.Update(tx, &current, db.Values{"logo_path": storagePath}); err != nil {
			return "", err
		}

		err = db.AfterCommit(tx, func(ctx context.Context) error {
			if err := disk.Put(ctx, storagePath, data); err != nil {
				_, _ = model.Query[models.Workspace]().WhereEq("id", workspaceID).
					Update(ctx, db.Values{"logo_path": previousValue})
				return fmt.Errorf("store workspace logo %d: %w", workspaceID, err)
			}
			if previousPath != "" && previousPath != storagePath {
				_ = disk.Delete(ctx, previousPath)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		return storagePath, nil
	})
}

// Remove clears workspaces.logo_path inside the caller's transaction and
// deletes the stored file from the public disk once that transaction
// commits. Removing when no logo is set is a no-op.
func Remove(ctx context.Context, workspace models.Workspace) error {
	disk := storage.Use("public")
	workspaceID := workspace.ID

	return db.Transaction(ctx, func(tx context.Context) error {
		current, err := model.Find[models.Workspace](tx, workspaceID)
		if err != nil {
			return err
		}
		if current.LogoPath == nil || *current.LogoPath == "" {
			return nil
		}
		oldPath := *current.LogoPath
		if err := model.Update(tx, &current, db.Values{"logo_path": nil}); err != nil {
			return err
		}
		return db.AfterCommit(tx, func(ctx context.Context) error {
			_ = disk.Delete(ctx, oldPath)
			return nil
		})
	})
}

func readUpload(upload Upload) ([]byte, error) {
	file, err := upload.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUploadBytes {
		return nil, fmt.Errorf("workspace logo upload exceeds %d bytes", maxUploadBytes)
	}
	return data, nil
}
