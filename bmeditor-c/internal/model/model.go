// Package model is the extension's view of a C or C++ workspace, whatever
// builds it: a Visual Studio solution, a CMake project, a plain folder, and
// later an Unreal project. Providers (internal/provider) make it; the
// Solution Explorer, the compilation database, Build and Debug only read it.
package model

// Workspace is an opened folder, as one project system sees it.
type Workspace struct {
	System string `json:"system"` // the provider's id: msbuild, cmake, loose
	Root   string `json:"root"`
	Name   string `json:"name"`
	// Solution is the tree the Solution Explorer shows.
	Solution *Solution `json:"solution,omitempty"`
	// Configurations are what can be built: Debug|x64, a CMake preset.
	Configurations []Configuration `json:"configurations"`
	Active         Configuration   `json:"active"`
	// Targets are what can be run or debugged, and Startup the one F5 and
	// Ctrl+F5 use, by Target.ID.
	Targets []Target `json:"targets"`
	Startup string   `json:"startup,omitempty"`
	// State is "ready", or "unconfigured" when the build system has to run
	// first (CMake's configure) before the workspace is complete.
	State string `json:"state"`
	// Problems are what could not be read, each about one file.
	Problems []string `json:"problems,omitempty"`
	// Cache is the provider's own, kept between its calls on this
	// workspace; never sent.
	Cache any `json:"-"`
}

// Configuration is one way to build: a solution's configuration and
// platform, or a CMake preset or build type.
type Configuration struct {
	Name     string `json:"name"`
	Platform string `json:"platform,omitempty"`
}

// Label is how the configuration is shown and stored: Debug|x64, or the
// name alone.
func (c Configuration) Label() string {
	if c.Platform == "" {
		return c.Name
	}
	return c.Name + "|" + c.Platform
}

// Solution is the root of the Solution Explorer.
type Solution struct {
	Path  string  `json:"path,omitempty"`
	Name  string  `json:"name"`
	Items []*Item `json:"items"`
}

// Item kinds.
const (
	KindFolder  = "folder"  // a solution folder
	KindProject = "project" // a project or a CMake target
	KindFilter  = "filter"  // a Visual Studio filter, or a folder of files
	KindFile    = "file"
)

// Item is a node of the Solution Explorer.
type Item struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Path string `json:"path,omitempty"` // a project's or a file's
	// Dir is the folder on disk a project, or a filter of a folder's files,
	// stands for: where New File puts a file. A Visual Studio filter has
	// the folder its files share, if they do.
	Dir string `json:"dir,omitempty"`
	// Filter is a Visual Studio filter's path, A\B, as the .filters file
	// writes it.
	Filter string `json:"filter,omitempty"`
	// Linked is a filter that is its Dir, as Unreal Engine's are: renaming
	// or moving it does the same to the folder.
	Linked   bool         `json:"linked,omitempty"`
	Children []*Item      `json:"children,omitempty"`
	Project  *ProjectInfo `json:"project,omitempty"`
	Error    string       `json:"error,omitempty"`
	// Deferred is a project whose files are read when it is opened
	// (Unreal Engine's own, of tens of thousands): the frontend asks for
	// them with the projectItems method.
	Deferred bool `json:"deferred,omitempty"`
}

// ProjectInfo is what the Properties pane shows of a project in the active
// configuration.
type ProjectInfo struct {
	ID          string   `json:"id"`   // the Target.ID it builds, if any
	Type        string   `json:"type"` // Application, StaticLibrary, DynamicLibrary, Utility, Makefile
	Toolset     string   `json:"toolset,omitempty"`
	Standard    string   `json:"standard,omitempty"` // c++20, c17
	Defines     []string `json:"defines,omitempty"`
	IncludeDirs []string `json:"includeDirs,omitempty"`
	Output      string   `json:"output,omitempty"`
	References  []string `json:"references,omitempty"` // other projects' names
	Built       bool     `json:"built"`                // built in the active configuration
}

// Target is something that can be run or debugged.
type Target struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Artifact string   `json:"artifact,omitempty"` // the program, once built
	Dir      string   `json:"dir,omitempty"`      // where it runs
	Args     []string `json:"args,omitempty"`     // what it runs with
	Runnable bool     `json:"runnable"`
}

// Lang is a translation unit's language.
type Lang string

const (
	C   Lang = "c"
	Cpp Lang = "c++"
)

// Unit is how one source file compiles, in neutral terms: the compilation
// database turns it into a command line in the compiler's own style.
type Unit struct {
	File     string   `json:"file"`
	Dir      string   `json:"dir"`
	Lang     Lang     `json:"lang"`
	Header   bool     `json:"header,omitempty"`   // a header given its own entry
	Standard string   `json:"standard,omitempty"` // c++20, c17, c++latest
	Defines  []string `json:"defines,omitempty"`  // NAME or NAME=value
	Undefs   []string `json:"undefs,omitempty"`
	Includes []string `json:"includes,omitempty"` // absolute
	System   []string `json:"system,omitempty"`   // system include folders, absolute
	Forced   []string `json:"forced,omitempty"`   // forced includes, absolute
	Extra    []string `json:"extra,omitempty"`    // flags in the compiler's own style
	Compiler string   `json:"compiler,omitempty"` // the compiler, when the project names one
}

// Command is a compilation database entry: what the build system says
// compiles a file, as it says it.
type Command struct {
	Directory string   `json:"directory"`
	File      string   `json:"file"`
	Arguments []string `json:"arguments"`
}

// Exec is a program to run: a build, a configure.
type Exec struct {
	Program string   `json:"program"`
	Args    []string `json:"args"`
	Dir     string   `json:"dir"`
	Env     []string `json:"env,omitempty"`
	// Parser says how its output reads as problems: msvc, gcc or cmake.
	Parser string `json:"parser"`
}
