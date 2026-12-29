package browser

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Decodo/pobear/pkg/utils"
)

func LoadMerged(embedded fs.FS, dir string) ([]*Manifest, error) {
	embeddedManifests, err := LoadFS(embedded)
	if err != nil {
		return nil, err
	}
	diskManifests, err := LoadFS(os.DirFS(dir))
	if err != nil {
		return nil, err
	}
	if len(diskManifests) > 0 {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		for _, m := range diskManifests {
			m.Dir = abs
		}
	}
	return merge(embeddedManifests, diskManifests), nil
}

func merge(embedded, disk []*Manifest) []*Manifest {
	merged := append([]*Manifest(nil), embedded...)
	index := make(map[string]int, len(merged))
	for i, m := range merged {
		index[m.Name] = i
	}
	for _, m := range disk {
		if i, ok := index[m.Name]; ok {
			merged[i] = m
			continue
		}
		index[m.Name] = len(merged)
		merged = append(merged, m)
	}
	return merged
}

func LoadFS(fsys fs.FS) ([]*Manifest, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var manifests []*Manifest
	files := map[string]string{}
	for _, entry := range entries {
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if entry.IsDir() || (ext != ".yaml" && ext != ".yml") {
			continue
		}
		data, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			return nil, err
		}
		m, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if first, ok := files[m.Name]; ok {
			return nil, fmt.Errorf("%s: %w", entry.Name(), utils.Errorf("name", "browser name %q is already used in %s", m.Name, first))
		}
		files[m.Name] = entry.Name()
		manifests = append(manifests, m)
	}
	return manifests, nil
}
