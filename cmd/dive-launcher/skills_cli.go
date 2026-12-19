package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/web-casa/divemakeup/internal/skills"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

type skillsListEntryJSON struct {
	Name          string               `json:"name"`
	Version       string               `json:"version,omitempty"`
	Description   string               `json:"description"`
	ExecutionMode skills.ExecutionMode `json:"execution_mode"`
	RiskCeiling   skills.RiskCeiling   `json:"risk_ceiling"`
	Trust         skills.TrustTier     `json:"trust"`
	Verified      bool                 `json:"verified"`
	OS            []string             `json:"os"`
	Apps          []string             `json:"apps"`
	Steps         int                  `json:"steps"`
	HasScriptsDir bool                 `json:"has_scripts_dir"`
	SourceSHA256  string               `json:"source_sha256"`
	Warnings      []string             `json:"warnings,omitempty"`
}

type skillsListReportJSON struct {
	Count  int                   `json:"count"`
	Skills []skillsListEntryJSON `json:"skills"`
	Errors []string              `json:"errors,omitempty"`
}

type skillsValidateReportJSON struct {
	Valid         bool                 `json:"valid"`
	Path          string               `json:"path"`
	Name          string               `json:"name,omitempty"`
	ExecutionMode skills.ExecutionMode `json:"execution_mode,omitempty"`
	RiskCeiling   skills.RiskCeiling   `json:"risk_ceiling,omitempty"`
	OS            []string             `json:"os,omitempty"`
	Steps         int                  `json:"steps,omitempty"`
	HasScriptsDir bool                 `json:"has_scripts_dir"`
	SourceSHA256  string               `json:"source_sha256,omitempty"`
	Warnings      []string             `json:"warnings,omitempty"`
	Error         string               `json:"error,omitempty"`
}

func runSkillsListCLI(asJSON bool) int {
	reg, err := skills.NewRegistry(skills.DefaultRegistryOptions())
	if err != nil {
		fmt.Fprintf(os.Stderr, "dive-launcher: failed to load desktop skills: %v\n", err)
		return 1
	}
	docs := reg.List()
	loadErrs := reg.LoadErrors()

	entries := make([]skillsListEntryJSON, 0, len(docs))
	for _, doc := range docs {
		var apps []string
		for _, a := range doc.Desktop.Apps {
			apps = append(apps, a.DisplayName)
		}
		ver := ""
		if doc.Metadata != nil {
			ver = doc.Metadata["version"]
		}
		entries = append(entries, skillsListEntryJSON{
			Name:          doc.Name,
			Version:       ver,
			Description:   doc.Description,
			ExecutionMode: doc.Desktop.ExecutionMode,
			RiskCeiling:   doc.Desktop.RiskCeiling,
			Trust:         doc.Trust,
			Verified:      !doc.Unverified,
			OS:            doc.Desktop.OS,
			Apps:          apps,
			Steps:         len(doc.Desktop.Steps),
			HasScriptsDir: doc.HasScriptsDir,
			SourceSHA256:  doc.SourceSHA256,
			Warnings:      doc.Warnings,
		})
	}

	var errMsgs []string
	for _, le := range loadErrs {
		errMsgs = append(errMsgs, fmt.Sprintf("%s: %v", le.Path, le.Err))
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(skillsListReportJSON{
			Count:  len(entries),
			Skills: entries,
			Errors: errMsgs,
		})
		return 0
	}

	tw := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tMODE\tRISK\tTRUST\tVERIFIED\tOS\tAPPS\tSTEPS")
	for _, e := range entries {
		verBadge := "unverified"
		if e.Verified {
			verBadge = "verified"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\n",
			e.Name,
			e.ExecutionMode,
			e.RiskCeiling,
			e.Trust,
			verBadge,
			strings.Join(e.OS, ","),
			strings.Join(e.Apps, ","),
			e.Steps,
		)
	}
	_ = tw.Flush()
	for _, msg := range errMsgs {
		fmt.Fprintf(os.Stderr, "warning: skipped invalid skill %s\n", msg)
	}
	return 0
}

func runSkillsValidateCLI(targetPath string, asJSON bool) int {
	redactedPath := telemetry.RedactUserHomePath(targetPath)
	info, err := os.Lstat(targetPath)
	if err != nil {
		return emitValidateResult(skillsValidateReportJSON{
			Valid: false,
			Path:  redactedPath,
			Error: err.Error(),
		}, asJSON)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return emitValidateResult(skillsValidateReportJSON{
			Valid: false,
			Path:  redactedPath,
			Error: skills.ErrSymlinkForbidden.Error(),
		}, asJSON)
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return emitValidateResult(skillsValidateReportJSON{
			Valid: false,
			Path:  redactedPath,
			Error: err.Error(),
		}, asJSON)
	}

	var doc *skills.SkillDocument
	if info.IsDir() {
		doc, err = skills.ParseSkillDir(absTarget, skills.TrustWorkspaceUntrusted)
	} else {
		doc, err = skills.ParseSkillFile(absTarget, skills.TrustWorkspaceUntrusted)
	}
	if err != nil {
		return emitValidateResult(skillsValidateReportJSON{
			Valid: false,
			Path:  redactedPath,
			Error: err.Error(),
		}, asJSON)
	}

	return emitValidateResult(skillsValidateReportJSON{
		Valid:         true,
		Path:          redactedPath,
		Name:          doc.Name,
		ExecutionMode: doc.Desktop.ExecutionMode,
		RiskCeiling:   doc.Desktop.RiskCeiling,
		OS:            doc.Desktop.OS,
		Steps:         len(doc.Desktop.Steps),
		HasScriptsDir: doc.HasScriptsDir,
		SourceSHA256:  doc.SourceSHA256,
		Warnings:      doc.Warnings,
	}, asJSON)
}

func emitValidateResult(rep skillsValidateReportJSON, asJSON bool) int {
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else if rep.Valid {
		fmt.Printf("PASS: skill %q valid (mode=%s risk=%s os=%s steps=%d sha256=%s)\n",
			rep.Name, rep.ExecutionMode, rep.RiskCeiling, strings.Join(rep.OS, ","), rep.Steps, rep.SourceSHA256[:12])
		for _, w := range rep.Warnings {
			fmt.Printf("WARN: %s\n", w)
		}
	} else {
		fmt.Fprintf(os.Stderr, "FAIL: %s: %s\n", rep.Path, rep.Error)
	}
	if !rep.Valid {
		return 1
	}
	return 0
}
