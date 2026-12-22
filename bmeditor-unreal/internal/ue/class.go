package ue

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Kind is a parent New C++ Class offers. The files come from the engine's
// own templates, the ones the Unreal Editor's wizard fills in.
type Kind struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Base     string `json:"base"` // with its prefix: AActor
	include  string
	template string
	spec     string // UCLASS(...)
}

var Kinds = []Kind{
	{"actor", "Actor", "AActor", "GameFramework/Actor.h", "ActorClass", ""},
	{"pawn", "Pawn", "APawn", "GameFramework/Pawn.h", "PawnClass", ""},
	{"character", "Character", "ACharacter", "GameFramework/Character.h", "CharacterClass", ""},
	{"component", "Actor Component", "UActorComponent", "Components/ActorComponent.h", "ActorComponentClass", "ClassGroup=(Custom), meta=(BlueprintSpawnableComponent)"},
	{"object", "Object", "UObject", "UObject/NoExportTypes.h", "UObjectClass", ""},
	{"interface", "Interface", "UInterface", "", "InterfaceClass", "MinimalAPI"},
	{"gamemode", "Game Mode Base", "AGameModeBase", "GameFramework/GameModeBase.h", "UObjectClass", ""},
	{"controller", "Player Controller", "APlayerController", "GameFramework/PlayerController.h", "UObjectClass", ""},
	{"subsystem", "Game Instance Subsystem", "UGameInstanceSubsystem", "Subsystems/GameInstanceSubsystem.h", "UObjectClass", ""},
	{"dataasset", "Data Asset", "UDataAsset", "Engine/DataAsset.h", "UObjectClass", ""},
	{"widget", "User Widget", "UUserWidget", "Blueprint/UserWidget.h", "UObjectClass", ""},
	{"empty", "None (plain C++)", "", "", "EmptyClass", ""},
}

var className = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// NewClass writes the header and source of a class, and answers them.
// folder is where in the module, "" for its top.
func (p *Project) NewClass(kind, name, module, folder string) (header, source string, err error) {
	var k *Kind
	for i := range Kinds {
		if Kinds[i].ID == kind {
			k = &Kinds[i]
		}
	}
	if k == nil {
		return "", "", fmt.Errorf("no kind of class %q", kind)
	}
	if !className.MatchString(name) {
		return "", "", errors.New("a class name is letters, digits and _, and starts with no digit")
	}
	if p.Engine == "" {
		return "", "", ErrNoEngine
	}
	var dir string
	for _, m := range p.Modules {
		if m.Name == module {
			dir = m.Dir
		}
	}
	if dir == "" {
		return "", "", fmt.Errorf("the project has no module %q", module)
	}
	folder = filepath.Clean(filepath.FromSlash(strings.Trim(strings.ReplaceAll(folder, `\`, "/"), "/ ")))
	if !filepath.IsLocal(folder) {
		return "", "", errors.New("the folder must be inside the module")
	}
	// A module split in Public and Private has the header in one and the
	// source in the other; else both are together.
	hdir, cdir, include := filepath.Join(dir, folder), filepath.Join(dir, folder), name+".h"
	if exists(filepath.Join(dir, "Public")) && exists(filepath.Join(dir, "Private")) {
		hdir, cdir = filepath.Join(dir, "Public", folder), filepath.Join(dir, "Private", folder)
		include = filepath.ToSlash(filepath.Join(folder, include))
	}
	header, source = filepath.Join(hdir, name+".h"), filepath.Join(cdir, name+".cpp")
	for _, f := range []string{header, source} {
		if exists(f) {
			return "", "", fmt.Errorf("%s exists already", f)
		}
	}
	prefixed := name
	if k.Base != "" {
		prefixed = k.Base[:1] + name
	} else {
		prefixed = "F" + name
	}
	values := map[string]string{
		"COPYRIGHT_LINE":               p.copyright(),
		"UNPREFIXED_CLASS_NAME":        name,
		"PREFIXED_CLASS_NAME":          prefixed,
		"PREFIXED_BASE_CLASS_NAME":     k.Base,
		"CLASS_MODULE_API_MACRO":       strings.ToUpper(module) + "_API ",
		"UCLASS_SPECIFIER_LIST":        k.spec,
		"MY_HEADER_INCLUDE_DIRECTIVE":  `#include "` + include + `"`,
		"BASE_CLASS_INCLUDE_DIRECTIVE": "",
	}
	if k.include != "" {
		values["BASE_CLASS_INCLUDE_DIRECTIVE"] = `#include "` + k.include + `"`
	}
	templates := filepath.Join(p.Engine, "Engine", "Content", "Editor", "Templates")
	var text [2]string
	for i, ext := range []string{".h", ".cpp"} {
		raw, err := os.ReadFile(filepath.Join(templates, k.template+ext+".template"))
		if err != nil {
			return "", "", fmt.Errorf("the engine's class template: %w", err)
		}
		text[i] = fill(string(trimBOM(raw)), values)
	}
	for i, f := range []string{header, source} {
		if err := create(f, text[i]); err != nil {
			if i == 1 {
				_ = os.Remove(header)
			}
			return "", "", err
		}
	}
	return header, source, nil
}

func create(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s exists already", path)
		}
		return err
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

var placeholder = regexp.MustCompile(`%([A-Z_]+)%`)

// fill puts the values in a template. A line left with nothing but the
// place of a value there is none for goes.
func fill(text string, values map[string]string) string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		filled := placeholder.ReplaceAllStringFunc(line, func(m string) string { return values[strings.Trim(m, "%")] })
		if filled != line && strings.TrimSpace(filled) == "" {
			continue
		}
		out = append(out, strings.TrimRight(filled, " \t"))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}

var notice = regexp.MustCompile(`(?m)^CopyrightNotice=(.+?)\s*$`)

// copyright is the notice of the Project Settings' Description page.
func (p *Project) copyright() string {
	raw, _ := os.ReadFile(filepath.Join(p.Dir, "Config", "DefaultGame.ini"))
	if m := notice.FindSubmatch(raw); m != nil {
		return "// " + strings.TrimPrefix(strings.Trim(string(m[1]), `"`), "// ")
	}
	return "// Fill out your copyright notice in the Description page of Project Settings."
}
