package model

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// SourceExts are the files the Solution Explorer shows of a folder that is
// not a solution: sources, headers and build files.
var SourceExts = map[string]bool{
	".c": true, ".cc": true, ".cpp": true, ".cxx": true, ".c++": true, ".m": true, ".mm": true,
	".h": true, ".hh": true, ".hpp": true, ".hxx": true, ".h++": true, ".inl": true, ".ipp": true, ".tpp": true, ".inc": true,
	".ixx": true, ".cppm": true, ".s": true, ".asm": true,
}

// BuildFiles are build files by name.
var BuildFiles = map[string]bool{"makefile": true, "gnumakefile": true, "cmakelists.txt": true, "cmakepresets.json": true, "cmakeuserpresets.json": true, ".bmeditor-c.json": true}

// Skipped is whether a folder holds no sources worth showing: hidden ones,
// build output, dependencies.
func Skipped(name string) bool {
	switch strings.ToLower(name) {
	case "build", "out", "dist", "node_modules", "target", "bin", "obj", "intermediate", "binaries", "saved", "deriveddatacache":
		return true
	}
	return strings.HasPrefix(name, ".")
}

// Sources are the files under root the Explorer shows, by absolute path,
// at most limit of them (0 for no limit).
func Sources(root string, limit int) []string {
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && Skipped(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := strings.ToLower(d.Name())
		if SourceExts[filepath.Ext(name)] || BuildFiles[name] {
			out = append(out, path)
			if limit > 0 && len(out) >= limit {
				return filepath.SkipAll
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// FileTree puts files under root in folders, as the Solution Explorer shows
// a project without filters: folders first, each by name. A file outside
// root goes under External.
func FileTree(root string, files []string) []*Item {
	top := &Item{}
	folders := map[string]*Item{"": top}
	var folder func(rel string) *Item
	folder = func(rel string) *Item {
		if f, ok := folders[rel]; ok {
			return f
		}
		parent, name := "", rel
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			parent, name = rel[:i], rel[i+1:]
		}
		f := &Item{Kind: KindFilter, Name: name}
		folders[rel] = f
		up := folder(parent)
		up.Children = append(up.Children, f)
		return f
	}
	seen := map[string]bool{}
	for _, path := range files {
		key := strings.ToLower(filepath.Clean(path))
		if seen[key] {
			continue
		}
		seen[key] = true
		rel, err := filepath.Rel(root, filepath.Dir(path))
		where := filepath.ToSlash(rel)
		if err != nil || strings.HasPrefix(where, "..") {
			where = "External"
		} else if where == "." {
			where = ""
		}
		f := folder(where)
		f.Children = append(f.Children, &Item{Kind: KindFile, Name: filepath.Base(path), Path: path})
	}
	SortItems(top.Children)
	return top.Children
}

// SortItems puts folders and filters before files, each by name, all the
// way down.
func SortItems(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Kind == KindFile, items[j].Kind == KindFile
		if a != b {
			return b
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	for _, it := range items {
		SortItems(it.Children)
	}
}
