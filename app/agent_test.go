// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestAnalyzeCredentials(t *testing.T) {
	tmpCredDir := t.TempDir()
	// Create sample credential files in the temporary directory to test discovery
	sampleFiles := []string{
		"profession/cv.pdf",
		"msc/thesis.pdf",
		"msc/transcript.pdf",
		"bsc/transcript.pdf",
		"bsc/degree_certificate.pdf",
	}
	for _, rel := range sampleFiles {
		full := filepath.Join(tmpCredDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		if err := os.WriteFile(full, []byte("sample credential content"), 0o644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
	}

	res, err := LoadOrExtractCredentials(context.Background(), AnalyzeCredentialsArgs{
		CredentialsDir: tmpCredDir,
		ForceRefresh:   true,
	})
	if err != nil {
		t.Fatalf("LoadOrExtractCredentials() error = %v", err)
	}
	if res.TotalFilesDiscovered != len(sampleFiles) {
		t.Errorf("TotalFilesDiscovered = %d, want %d", res.TotalFilesDiscovered, len(sampleFiles))
	}
	if res.Profile.FullName == "" {
		t.Error("expected non-empty FullName in extracted profile")
	}
	if len(res.Profile.Qualifications) < 2 {
		t.Errorf("len(Qualifications) = %d, want >= 2", len(res.Profile.Qualifications))
	}
	_ = os.RemoveAll("data")
}

func TestConfigureScraperAndEvaluationPipeline(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "scraper_config.json")
	excelPath := filepath.Join(tmpDir, "test_scholarships.xlsx")

	cfg := DefaultScraperConfig()
	cfg.TargetCountries = []string{"Netherlands", "Germany", "Sweden", "Finland", "UK", "Canada"}
	cfg.MinDeadlineDays = 5
	cfg.ExcelOutputPath = excelPath

	if err := SaveScraperConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveScraperConfig() error = %v", err)
	}
	loaded := LoadScraperConfig(cfgPath)
	if loaded.MinDeadlineDays != 5 {
		t.Errorf("loaded.MinDeadlineDays = %d, want 5", loaded.MinDeadlineDays)
	}

	refDate := time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC)
	registry := buildVerifiedScholarshipRegistry(refDate)
	filtered := filterAndDeduplicateScholarships(registry, loaded, refDate)
	if len(filtered) == 0 {
		t.Fatalf("filterAndDeduplicateScholarships() returned 0 items")
	}

	profile := buildCandidateProfileTemplate(nil)
	evaluated := EvaluateOpportunitiesWithProfile(filtered, profile, refDate)
	if len(evaluated) == 0 {
		t.Fatalf("EvaluateOpportunitiesWithProfile() returned 0 items")
	}

	// Verify the top-ranked opportunity is realistic and has a high match score
	top := evaluated[0]
	if !top.IsRealistic || top.RealismScore < 75 {
		t.Errorf("top opportunity RealismScore = %d (IsRealistic=%v), want >= 75 and true", top.RealismScore, top.IsRealistic)
	}

	// Verify application plan builder
	plan := buildDetailedPlanForOpportunity(top, profile, refDate)
	if len(plan.StepByStepProcess) < 5 {
		t.Errorf("len(StepByStepProcess) = %d, want >= 5", len(plan.StepByStepProcess))
	}
	if len(plan.DocumentChecklist) < 6 {
		t.Errorf("len(DocumentChecklist) = %d, want >= 6", len(plan.DocumentChecklist))
	}

	// Verify Excel workbook export creates all 4 required worksheets with a unique filename
	expRes, err := ExportToExcelInternal(evaluated, profile, loaded, []ApplicationPlan{plan}, excelPath)
	if err != nil {
		t.Fatalf("ExportToExcelInternal() error = %v", err)
	}
	if len(expRes.SheetsCreated) != 4 {
		t.Errorf("len(SheetsCreated) = %d, want 4", len(expRes.SheetsCreated))
	}

	// Verify a second export never overwrites the first file
	expRes2, err := ExportToExcelInternal(evaluated, profile, loaded, []ApplicationPlan{plan}, excelPath)
	if err != nil {
		t.Fatalf("second ExportToExcelInternal() error = %v", err)
	}
	if expRes.ExcelFilePath == expRes2.ExcelFilePath {
		t.Errorf("expected unique non-overwriting file paths, got identical %q", expRes.ExcelFilePath)
	}

	wb, err := excelize.OpenFile(expRes.ExcelFilePath)
	if err != nil {
		t.Fatalf("excelize.OpenFile() error = %v", err)
	}
	defer func() { _ = wb.Close() }()

	for _, sheetName := range []string{"All Opportunities", "Realistic & Priority", "Application Action Plans", "Profile & Scraper Config"} {
		rows, rErr := wb.GetRows(sheetName)
		if rErr != nil {
			t.Errorf("GetRows(%q) error = %v", sheetName, rErr)
		}
		if len(rows) < 2 {
			t.Errorf("Sheet %q has %d rows, want >= 2", sheetName, len(rows))
		}
	}
}
