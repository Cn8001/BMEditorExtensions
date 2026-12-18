// Package fileops does the Solution Explorer's New File, New Folder,
// Rename, Delete and Move: on disk, and in a Visual Studio project's
// .vcxproj and .vcxproj.filters, as Visual Studio does them.
package fileops

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/msbuild"
)

// Node is a row of the Solution Explorer, as the frontend names it.
type Node struct {
	Kind    string `json:"kind"`              // project, filter or file
	Path    string `json:"path,omitempty"`    // a file's, a project's
	Dir     string `json:"dir,omitempty"`     // the folder a filter or project is
	Filter  string `json:"filter,omitempty"`  // a Visual Studio filter, A\B
	Linked  bool   `json:"linked,omitempty"`  // a filter that is its Dir
	Project string `json:"project,omitempty"` // the Path of the project it is in
}

// Renamed is a file or folder that moved on disk: the editor's tabs on it
// follow.
type Renamed struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Ops are the operations on one open workspace.
type Ops struct {
	WS *model.Workspace
}

// vcx is the Visual Studio project n is in, if it is one of the
// workspace's.
func (o Ops) vcx(n Node) string {
	if !strings.EqualFold(filepath.Ext(n.Project), ".vcxproj") {
		return ""
	}
	if o.WS == nil || o.WS.Solution == nil || !hasProject(o.WS.Solution.Items, n.Project) {
		return ""
	}
	return n.Project
}

func hasProject(items []*model.Item, path string) bool {
	for _, it := range items {
		if it.Kind == model.KindProject && strings.EqualFold(it.Path, path) {
			return true
		}
		if hasProject(it.Children, path) {
			return true
		}
	}
	return false
}

// filtered is whether n is a Visual Studio filter that is not a folder:
// what happens to it happens in the .filters file alone.
func filtered(n Node) bool { return n.Kind == model.KindFilter && n.Filter != "" && !n.Linked }

// filters is whether project keeps its files in filters.
func filters(project string) bool {
	_, err := os.Stat(project + ".filters")
	return project != "" && err == nil
}

// inside refuses a path outside the open folder.
func (o Ops) inside(path string) error {
	rel, err := filepath.Rel(o.WS.Root, path)
	if path == "" || err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the open folder", path)
	}
	return nil
}

// validName refuses a name that would leave its folder or that Windows
// cannot keep.
func validName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:*?"<>|`) || strings.TrimRight(name, ". ") != name {
		return fmt.Errorf("%q is not a name", name)
	}
	return nil
}

// folderOf is where a new file under parent goes: its folder, else its
// project's.
func folderOf(parent Node) string {
	if parent.Dir != "" {
		return parent.Dir
	}
	if parent.Project != "" {
		if strings.EqualFold(filepath.Ext(parent.Project), ".vcxproj") {
			return filepath.Dir(parent.Project)
		}
		if info, err := os.Stat(parent.Project); err == nil && info.IsDir() {
			return parent.Project
		}
		return filepath.Dir(parent.Project)
	}
	return ""
}

// NewFile makes an empty file name under parent, and adds it to parent's
// project. It answers the file's path.
func (o Ops) NewFile(parent Node, name string) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	path := filepath.Join(folderOf(parent), name)
	if err := o.inside(path); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("%s is there already", name)
		}
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if project := o.vcx(parent); project != "" {
		filter := ""
		if parent.Kind == model.KindFilter && filters(project) {
			filter = parent.Filter
		}
		if err := msbuild.AddFile(project, path, filter); err != nil {
			return path, fmt.Errorf("made, but not added to %s: %w", filepath.Base(project), err)
		}
	}
	return path, nil
}

// NewFolder makes a folder name under parent; in a Visual Studio project
// with filters, a filter, and its folder too when filters are folders
// there.
func (o Ops) NewFolder(parent Node, name string) error {
	if err := validName(name); err != nil {
		return err
	}
	project := o.vcx(parent)
	virtual := project != "" && filters(project) && (parent.Kind == model.KindProject || parent.Filter != "")
	if !virtual || parent.Linked {
		path := filepath.Join(folderOf(parent), name)
		if err := o.inside(path); err != nil {
			return err
		}
		if err := os.Mkdir(path, 0o755); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("%s is there already", name)
			}
			return err
		}
	}
	if virtual {
		return msbuild.AddFilter(project, join(parent.Filter, name))
	}
	return nil
}

func join(filter, name string) string {
	if filter == "" {
		return name
	}
	return filter + `\` + name
}

// Rename names n name, in the same folder or filter.
func (o Ops) Rename(n Node, name string) ([]Renamed, error) {
	if err := validName(name); err != nil {
		return nil, err
	}
	project := o.vcx(n)
	switch {
	case n.Kind == model.KindFile:
		to := filepath.Join(filepath.Dir(n.Path), name)
		return o.move(project, n.Path, to)
	case filtered(n):
		if project == "" {
			return nil, fmt.Errorf("%s is not a project's", n.Filter)
		}
		return nil, msbuild.RenameFilter(project, n.Filter, join(parentFilter(n.Filter), name))
	case n.Kind == model.KindFilter && n.Dir != "":
		moved, err := o.move(project, n.Dir, filepath.Join(filepath.Dir(n.Dir), name))
		if err == nil && n.Linked && project != "" {
			err = msbuild.RenameFilter(project, n.Filter, join(parentFilter(n.Filter), name))
		}
		return moved, err
	}
	return nil, errors.New("only files, folders and filters are renamed here")
}

func parentFilter(filter string) string {
	if i := strings.LastIndex(filter, `\`); i >= 0 {
		return filter[:i]
	}
	return ""
}

// move moves from to to on disk, and in project's items.
func (o Ops) move(project, from, to string) ([]Renamed, error) {
	if err := o.inside(from); err != nil {
		return nil, err
	}
	if err := o.inside(to); err != nil {
		return nil, err
	}
	if from == to {
		return nil, nil
	}
	// A change of case alone is the same file to Windows: that is fine.
	if _, err := os.Lstat(to); err == nil && !strings.EqualFold(to, from) {
		return nil, fmt.Errorf("%s is there already", filepath.Base(to))
	}
	if rel, err := filepath.Rel(from, to); err == nil && !strings.HasPrefix(rel, "..") {
		return nil, fmt.Errorf("%s cannot go into itself", filepath.Base(from))
	}
	if err := os.Rename(from, to); err != nil {
		return nil, err
	}
	moved := []Renamed{{From: from, To: to}}
	if project != "" {
		if err := msbuild.MoveFiles(project, from, to); err != nil {
			return moved, fmt.Errorf("moved, but %s still names it: %w", filepath.Base(project), err)
		}
	}
	return moved, nil
}

// Delete deletes n: a file or folder from disk and from its project. A
// Visual Studio filter that is not a folder leaves the project with its
// files, which stay on disk, as Visual Studio's Remove does.
func (o Ops) Delete(n Node) error {
	project := o.vcx(n)
	switch {
	case filtered(n):
		if project == "" {
			return fmt.Errorf("%s is not a project's", n.Filter)
		}
		_, err := msbuild.RemoveFilter(project, n.Filter)
		return err
	case n.Kind == model.KindFile || n.Kind == model.KindFilter && n.Dir != "":
		path := n.Path
		if n.Kind == model.KindFilter {
			path = n.Dir
		}
		if err := o.inside(path); err != nil {
			return err
		}
		if _, err := os.Lstat(path); err != nil {
			return err
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
		if project == "" {
			return nil
		}
		if n.Linked {
			_, err := msbuild.RemoveFilter(project, n.Filter)
			return err
		}
		return msbuild.RemoveFiles(project, path)
	}
	return errors.New("only files, folders and filters are deleted here")
}

// Exclude takes a file out of its Visual Studio project and leaves it on
// disk.
func (o Ops) Exclude(n Node) error {
	project := o.vcx(n)
	if project == "" || n.Kind != model.KindFile {
		return errors.New("only a Visual Studio project's files are excluded")
	}
	return msbuild.RemoveFiles(project, n.Path)
}

// Move puts n under target: into its folder, or, between a Visual Studio
// project's filters, into its filter with the file where it is.
func (o Ops) Move(n, target Node) ([]Renamed, error) {
	project := o.vcx(n)
	if !strings.EqualFold(n.Project, target.Project) && (project != "" || o.vcx(target) != "") {
		return nil, errors.New("a file moves between Visual Studio projects by Remove and Add")
	}
	toFilter := target.Kind == model.KindFilter && target.Filter != "" || target.Kind == model.KindProject && filters(project)
	if filtered(target) || target.Kind == model.KindProject && filters(project) && !target.Linked {
		// Into a filter that is not a folder: the .filters file alone.
		switch {
		case n.Kind == model.KindFile:
			return nil, msbuild.SetFilter(project, n.Path, target.Filter)
		case n.Kind == model.KindFilter && n.Filter != "":
			to := join(target.Filter, n.Filter[strings.LastIndex(n.Filter, `\`)+1:])
			if _, inside := underFilter(target.Filter, n.Filter); inside {
				return nil, fmt.Errorf("%s cannot go into itself", n.Filter)
			}
			return nil, msbuild.RenameFilter(project, n.Filter, to)
		}
		return nil, errors.New("a folder goes into a folder")
	}
	dir := folderOf(target)
	if dir == "" {
		return nil, errors.New("that is not a folder")
	}
	from := n.Path
	if n.Kind == model.KindFilter {
		from = n.Dir
	}
	if from == "" {
		return nil, errors.New("a filter goes into a filter")
	}
	moved, err := o.move(project, from, filepath.Join(dir, filepath.Base(from)))
	if err != nil || project == "" || !toFilter {
		return moved, err
	}
	// Filters that are folders: the filter goes where the folder went.
	to := filepath.Join(dir, filepath.Base(from))
	if n.Kind == model.KindFile {
		return moved, msbuild.SetFilter(project, to, target.Filter)
	}
	if n.Linked {
		return moved, msbuild.RenameFilter(project, n.Filter, join(target.Filter, n.Filter[strings.LastIndex(n.Filter, `\`)+1:]))
	}
	return moved, nil
}

// underFilter is whether name is filter or under it.
func underFilter(name, filter string) (string, bool) {
	if strings.EqualFold(name, filter) {
		return "", true
	}
	if len(name) > len(filter) && strings.EqualFold(name[:len(filter)], filter) && name[len(filter)] == '\\' {
		return name[len(filter):], true
	}
	return "", false
}
