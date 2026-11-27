package ai

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/knights-analytics/hugot/util/fileutil"
)

// errReadOnly is returned by the write operations of readOnlyFS.
var errReadOnly = errors.New("ai: the builtin model files are read-only")

// readOnlyFS serves an fs.FS, such as the embedded model, to hugot, which
// otherwise reads models from the operating system's files.
type readOnlyFS struct{ fsys fs.FS }

var _ fileutil.FileSystem = readOnlyFS{}

func (r readOnlyFS) OpenFile(_ context.Context, name string) (io.ReadCloser, error) {
	return r.fsys.Open(path.Clean(name))
}

func (r readOnlyFS) FileExists(_ context.Context, name string) (bool, error) {
	_, err := fs.Stat(r.fsys, path.Clean(name))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

func (r readOnlyFS) FileStats(_ context.Context, name string) (os.FileInfo, error) {
	return fs.Stat(r.fsys, path.Clean(name))
}

// Walk visits root and everything under it, as hugot's own file system
// does: parent is relative to root, and files come with a reader.
func (r readOnlyFS) Walk(ctx context.Context, root string, visit fileutil.OnVisit) error {
	root = path.Clean(root)
	return fs.WalkDir(r.fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		parent := ""
		if dir := path.Dir(p); dir != root && p != root {
			parent = dir[len(root)+1:]
		}
		var reader io.ReadCloser
		if !d.IsDir() {
			if reader, err = r.fsys.Open(p); err != nil {
				return err
			}
		}
		more, err := visit(ctx, root, parent, info, reader)
		if reader != nil {
			err = errors.Join(err, reader.Close())
		}
		switch {
		case err != nil:
			return err
		case !more:
			return fs.SkipDir
		}
		return nil
	})
}

func (readOnlyFS) CopyFile(context.Context, string, string) error { return errReadOnly }

func (readOnlyFS) DeleteFile(context.Context, string) error { return errReadOnly }

func (readOnlyFS) NewFileWriter(context.Context, string, string) (io.WriteCloser, error) {
	return nil, errReadOnly
}
