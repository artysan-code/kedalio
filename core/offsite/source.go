package offsite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Source is where Restore reads copies and tags from: the S3 store (*Client) or a local folder (DirSource). Restore's
// trust checks run on what a Source gives, whichever it is.
type Source interface {
	// List is the objects in name order.
	List(ctx context.Context) ([]Object, error)
	// Get writes the named object to w and returns the bytes written.
	Get(ctx context.Context, name string, w io.Writer) (int64, error)
	// GetUpTo is Get that gives up when the object is longer than max bytes.
	GetUpTo(ctx context.Context, name string, w io.Writer, max int64) (int64, error)
}

var _ Source = (*Client)(nil)

// DirSource reads the encrypted copies and their tags from a folder the core's -backup-dir wrote, or one copied from it.
type DirSource struct{ Dir string }

var _ Source = DirSource{}

// List is the regular files directly in the folder, in name order; Restore ignores the ones that are not copies or tags.
func (s DirSource) List(ctx context.Context) ([]Object, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	var out []Object
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, Object{Name: e.Name(), Size: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s DirSource) Get(ctx context.Context, name string, w io.Writer) (int64, error) {
	return s.GetUpTo(ctx, name, w, 1<<62)
}

func (s DirSource) GetUpTo(ctx context.Context, name string, w io.Writer, max int64) (int64, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return 0, fmt.Errorf("%q is not a file name in the folder", name)
	}
	f, err := os.Open(filepath.Join(s.Dir, name))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	// one byte past max shows a file longer than it, as the S3 client does for a body that is
	n, err := io.Copy(w, io.LimitReader(f, max+1))
	if err == nil && n > max {
		err = errors.New("get " + name + ": longer than the size listed")
	}
	return n, err
}
