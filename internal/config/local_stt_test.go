package config

import (
	"testing"
)

func TestCuratedLocalSTTModelCatalog(t *testing.T) {
	models := CuratedLocalSTTModels()
	if len(models) != 1 {
		t.Fatalf("expected 1 curated local STT model, got %d", len(models))
	}
	spec, ok := LookupLocalSTTModel("sensevoice-small-int8")
	if !ok {
		t.Fatal("expected sensevoice-small-int8 in catalog")
	}
	if err := ValidateLocalSTTModelSpec(spec); err != nil {
		t.Fatalf("ValidateLocalSTTModelSpec failed: %v", err)
	}
	if spec.DisplayName != "SenseVoice-Small int8" {
		t.Fatalf("unexpected display name: %q", spec.DisplayName)
	}
	if spec.SizeBytes != 165783878 {
		t.Fatalf("unexpected size_bytes: %d", spec.SizeBytes)
	}
	if spec.SHA256 != "7305f7905bfcf77fa0b39388a313f3da35c68d971661a65475b56fb2162c8e63" {
		t.Fatalf("unexpected sha256: %q", spec.SHA256)
	}
	if spec.License != "FunASR Model License" {
		t.Fatalf("unexpected license: %q", spec.License)
	}
	if spec.ModelRelFile != "model.int8.onnx" || spec.TokensRelFile != "tokens.txt" {
		t.Fatalf("unexpected model/tokens rel files: %q / %q", spec.ModelRelFile, spec.TokensRelFile)
	}
	if spec.ArchiveFormat != "tar.bz2" {
		t.Fatalf("unexpected archive format: %q", spec.ArchiveFormat)
	}

	// Ensure defensive copy on Languages slice.
	spec.Languages[0] = "mutated"
	fresh, _ := LookupLocalSTTModel("SenseVoice-Small-Int8")
	if fresh.Languages[0] != "zh" {
		t.Fatalf("catalog Languages slice was mutated: %v", fresh.Languages)
	}
}

func TestCuratedLocalSTTRuntimesAllSixTargets(t *testing.T) {
	want := map[string]struct {
		sha    string
		size   int64
		binary string
	}{
		"darwin/arm64":  {"c90764fa60b1a9df34e67e2770a41d1f55e7e412c0f8a38cf43415b5ab8e028e", 32212661, "sherpa-onnx-offline"},
		"darwin/amd64":  {"c4b5c47486516affccd26200e14dd0c4553fee1e8239bce901dac4e9948d7bf5", 36139889, "sherpa-onnx-offline"},
		"linux/amd64":   {"941e4d2617bd6cc7a57c0b5db13d1066cecaf1972c500e885bbfd754d441f4d0", 45551496, "sherpa-onnx-offline"},
		"linux/arm64":   {"e17a7c8a8871863f7d6ea5521d33b1ac9700dbf5ee131772834fbe17a1eced4e", 43867763, "sherpa-onnx-offline"},
		"windows/amd64": {"1499cb2ef70798fec2cd9061ef7d632b4cd437bb6505d253d19f8fa4156bba24", 27600878, "sherpa-onnx-offline.exe"},
		"windows/arm64": {"45dc04df60957f4385dddea2fa55695381a03641305955788db768b7d62fb206", 26469289, "sherpa-onnx-offline.exe"},
	}
	rts := CuratedLocalSTTRuntimes()
	if len(rts) != len(want) {
		t.Fatalf("expected %d runtimes, got %d", len(want), len(rts))
	}
	for _, rt := range rts {
		if err := ValidateLocalSTTRuntimeSpec(rt); err != nil {
			t.Fatalf("runtime %s/%s failed validation: %v", rt.GOOS, rt.GOARCH, err)
		}
		key := rt.GOOS + "/" + rt.GOARCH
		exp, ok := want[key]
		if !ok {
			t.Fatalf("unexpected runtime target %s", key)
		}
		if rt.Tag != PinnedSherpaOnnxTag || rt.License != "Apache-2.0" {
			t.Fatalf("runtime %s tag/license mismatch: %q %q", key, rt.Tag, rt.License)
		}
		if rt.SHA256 != exp.sha || rt.SizeBytes != exp.size || rt.BinaryName != exp.binary {
			t.Fatalf("runtime %s mismatch: got sha=%q size=%d bin=%q", key, rt.SHA256, rt.SizeBytes, rt.BinaryName)
		}
	}
}

func TestLocalSTTValidationRejectsUnsafeInputs(t *testing.T) {
	badURLs := []string{
		"",
		"http://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/a.tar.bz2",
		"https://user:pass@github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/a.tar.bz2",
		"https://github.com:8443/k2-fsa/sherpa-onnx/releases/download/v2.0.4/a.tar.bz2",
		"https://evil.example.com/a.tar.bz2",
		"https://github.com.evil.example/a.tar.bz2",
		"https://huggingface.co/model.tar.bz2",
	}
	for _, u := range badURLs {
		if err := ValidateLocalSTTDownloadURL(u); err == nil {
			t.Errorf("expected disallowed URL %q to fail", u)
		}
	}
	goodURLs := []string{
		"https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.4/a.tar.bz2",
		"https://objects.githubusercontent.com/github-production-release-asset/123",
		"https://release-assets.githubusercontent.com/github-production-release-asset/123",
	}
	for _, u := range goodURLs {
		if err := ValidateLocalSTTDownloadURL(u); err != nil {
			t.Errorf("expected allowed URL %q to pass, got %v", u, err)
		}
	}

	if ValidateLocalSTTSHA256("7305F7905BFCF77FA0B39388A313F3DA35C68D971661A65475B56FB2162C8E63") {
		t.Error("uppercase SHA-256 must be rejected")
	}
	if ValidateLocalSTTSHA256("short") {
		t.Error("short SHA-256 must be rejected")
	}

	spec, _ := LookupLocalSTTModel(DefaultLocalSTTModelID)
	for _, badID := range []string{"", "../bad", "UPPER", "bad/id", "bad.", "a..b", "-start"} {
		bm := spec
		bm.ID = badID
		if err := ValidateLocalSTTModelSpec(bm); err == nil {
			t.Errorf("expected unsafe model ID %q to fail", badID)
		}
	}
	for _, badRel := range []string{"../escape.onnx", "CON.onnx", "nul", "dir/model.", "dir/model ", "dir/model:ads"} {
		bm := spec
		bm.ModelRelFile = badRel
		if err := ValidateLocalSTTModelSpec(bm); err == nil {
			t.Errorf("expected unsafe ModelRelFile %q to fail", badRel)
		}
	}
	badModel := spec
	badModel.License = ""
	if err := ValidateLocalSTTModelSpec(badModel); err == nil {
		t.Error("expected empty License to fail")
	}

	rt, _ := LookupLocalSTTRuntime("linux", "amd64")
	rt.BinaryName = "bin/sherpa-onnx-offline"
	if err := ValidateLocalSTTRuntimeSpec(rt); err == nil {
		t.Error("expected slash in BinaryName to fail")
	}
}
