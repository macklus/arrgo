package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/search/quality"
)

// Profile is a stored quality profile.
type Profile struct {
	ID int64
	quality.Profile
}

// Profiles lists every profile by name.
func (a App) Profiles(ctx context.Context) ([]Profile, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT id, def_json FROM quality_profiles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Profile
	for rows.Next() {
		var p Profile
		var def string
		if err := rows.Scan(&p.ID, &def); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(def), &p.Profile); err != nil {
			return nil, fmt.Errorf("profile %d: %w", p.ID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Profile returns one profile.
func (a App) Profile(ctx context.Context, id int64) (Profile, error) {
	p := Profile{ID: id}
	var def string
	err := a.R.QueryRowContext(ctx, `SELECT def_json FROM quality_profiles WHERE id = ?`, id).Scan(&def)
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrNotFound
	}
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal([]byte(def), &p.Profile)
}

// SaveProfile inserts (ID 0) or updates a validated profile.
func (a App) SaveProfile(ctx context.Context, p Profile) (int64, error) {
	if err := p.Validate(); err != nil {
		return 0, err
	}
	if p.Kind == "" {
		p.Kind = string(core.KindMovie)
	}
	def, _ := json.Marshal(p.Profile)
	if p.ID == 0 {
		res, err := a.W.ExecContext(ctx, `INSERT INTO quality_profiles(name, kind, def_json) VALUES (?, ?, ?)`, p.Name, p.Kind, string(def))
		if err != nil {
			return 0, fmt.Errorf("create profile %s: %w", p.Name, err)
		}
		return res.LastInsertId()
	}
	_, err := a.W.ExecContext(ctx, `UPDATE quality_profiles SET name = ?, kind = ?, def_json = ? WHERE id = ?`, p.Name, p.Kind, string(def), p.ID)
	if err != nil {
		return 0, fmt.Errorf("update profile %s: %w", p.Name, err)
	}
	return p.ID, nil
}

// DeleteProfile removes a profile that nothing uses.
func (a App) DeleteProfile(ctx context.Context, id int64) error {
	var n int
	a.R.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM entities WHERE profile_id = ?) + (SELECT count(*) FROM root_folders WHERE profile_id = ?)`, id, id).Scan(&n)
	if n > 0 {
		return errors.New("the profile is in use by root folders or library items")
	}
	_, err := a.W.ExecContext(ctx, `DELETE FROM quality_profiles WHERE id = ?`, id)
	return err
}

// RootFolder is a stored root folder.
type RootFolder struct {
	ID        int64
	Kind      core.MediaKind
	Path      string
	ProfileID int64
}

// FreeBytes returns the free space of the folder, or -1 when unknown.
func (r RootFolder) FreeBytes() int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(r.Path, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// Writable reports whether the folder exists and can be written.
func (r RootFolder) Writable() error {
	fi, err := os.Stat(r.Path)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", r.Path)
	}
	f, err := os.CreateTemp(r.Path, ".arrgo-write-test-*")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

// CanWrite reports whether the folder exists and the process may write it, by its
// permissions only: nothing is written, so a periodic check does not wake the disk.
func (r RootFolder) CanWrite() error {
	fi, err := os.Stat(r.Path)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", r.Path)
	}
	const wOK = 2
	if err := syscall.Access(r.Path, wOK); err != nil {
		return fmt.Errorf("%s: %w", r.Path, err)
	}
	return nil
}

// RootFolders lists root folders, optionally only of one kind ("" = all).
func (a App) RootFolders(ctx context.Context, kind core.MediaKind) ([]RootFolder, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT id, kind, path, coalesce(profile_id, 0) FROM root_folders
		WHERE ? = '' OR kind = ? ORDER BY kind, path`, kind, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RootFolder
	for rows.Next() {
		var r RootFolder
		if err := rows.Scan(&r.ID, &r.Kind, &r.Path, &r.ProfileID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RootFolder returns one root folder.
func (a App) RootFolder(ctx context.Context, id int64) (RootFolder, error) {
	r := RootFolder{ID: id}
	err := a.R.QueryRowContext(ctx, `SELECT kind, path, coalesce(profile_id, 0) FROM root_folders WHERE id = ?`, id).Scan(&r.Kind, &r.Path, &r.ProfileID)
	if errors.Is(err, sql.ErrNoRows) {
		return r, core.ErrNotFound
	}
	return r, err
}

// SaveRootFolder inserts (ID 0) or updates a root folder.
func (a App) SaveRootFolder(ctx context.Context, r RootFolder) (int64, error) {
	if !r.Kind.Valid() {
		return 0, fmt.Errorf("unknown kind %q", r.Kind)
	}
	if r.Path == "" || r.Path[0] != '/' {
		return 0, errors.New("the path must be absolute")
	}
	var prof any
	if r.ProfileID > 0 {
		prof = r.ProfileID
	}
	if r.ID == 0 {
		res, err := a.W.ExecContext(ctx, `INSERT INTO root_folders(kind, path, profile_id) VALUES (?, ?, ?)`, r.Kind, r.Path, prof)
		if err != nil {
			return 0, fmt.Errorf("create root folder %s: %w", r.Path, err)
		}
		return res.LastInsertId()
	}
	_, err := a.W.ExecContext(ctx, `UPDATE root_folders SET kind = ?, path = ?, profile_id = ? WHERE id = ?`, r.Kind, r.Path, prof, r.ID)
	return r.ID, err
}

// DeleteRootFolder removes a root folder that no library item uses.
func (a App) DeleteRootFolder(ctx context.Context, id int64) error {
	var n int
	a.R.QueryRowContext(ctx, `SELECT count(*) FROM entities WHERE root_id = ?`, id).Scan(&n)
	if n > 0 {
		return errors.New("the root folder is in use by library items")
	}
	if _, err := a.W.ExecContext(ctx, `DELETE FROM library_files WHERE root_id = ?`, id); err != nil {
		return err
	}
	_, err := a.W.ExecContext(ctx, `DELETE FROM root_folders WHERE id = ?`, id)
	return err
}
