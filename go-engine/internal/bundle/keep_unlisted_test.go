// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A save of somebody else can have a file in the folder of a config set that the set does not list. No
// rule has judged that file, so an update does not take it over, also when it judges nothing.
func TestAnUpdateTakesOnlyTheListedFilesOfASet(t *testing.T) {
	const id = "apps.v2"
	dir := t.TempDir()
	root := filepath.Join(dir, "v2")
	writeCaptureFile(t, filepath.Join(root, "prefs.json"), []byte("prefs"))
	module, err := modules.ParseModuleJSON([]byte(`{"moduleSchemaVersion": 2, "id": "apps.v2", "displayName": "V2", "sensitivity": "low",
		"matches": {}, "config": {"sets": [{"id": "preferences", "generations": [{"id": "g1", "order": 1, "capture": {"files": [
			{"source": "${instance.root}/prefs.json", "dest": "prefs.json"}]}}]}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	plan := testGenerationCapturePlan(t, id, "instance-a", root, false, false)
	plan.Module, plan.Set, plan.Generation = module, &module.Config.Sets[0], &module.Config.Sets[0].Generations[0]
	request := testCaptureBundleRequest(t, dir, []*modules.Module{module}, []ConfigSetCapturePlan{plan})
	if _, err := CreateCaptureBundle(request); err != nil {
		t.Fatal(err)
	}

	saved, err := zip.OpenReader(request.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close() // also after a failure
	strange, err := os.Create(filepath.Join(dir, "strange.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer strange.Close()
	writer := zip.NewWriter(strange)
	listed := ""
	for _, file := range saved.File {
		if err := writer.Copy(file); err != nil {
			t.Fatal(err)
		}
		if path.Base(file.Name) == "prefs.json" {
			listed = file.Name
		}
	}
	unlisted := path.Join(path.Dir(listed), "account.json")
	added, err := writer.Create(unlisted)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := added.Write([]byte("a login")); err != nil {
		t.Fatal(err)
	}
	for _, file := range []io.Closer{writer, strange, saved} { // Windows replaces no open file
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}

	module.Config.InstanceDetectors = []modules.InstanceDetectorDef{{ID: "path", Type: "path", Glob: filepath.Join(dir, "v*")}}
	for _, leaveOut := range []bool{true, false} {
		request.Modules, request.GenerationPlans = nil, nil
		request.Keep = &KeptSettings{Save: strange.Name(), Catalog: map[string]*modules.Module{id: module}, LeaveOut: leaveOut}
		if _, err := CreateCaptureBundle(request); err != nil {
			t.Fatal(err)
		}
		var names []string
		for name := range readBundleFiles(t, request.OutputPath) {
			names = append(names, name)
		}
		if !slices.Contains(names, listed) || slices.Contains(names, unlisted) {
			t.Errorf("leave out %v: %q", leaveOut, names)
		}
	}
}
