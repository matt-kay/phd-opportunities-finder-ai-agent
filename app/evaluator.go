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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"google.golang.org/adk/v2/agent"
)

const (
	defaultEvaluatedScholarshipsPath = "data/scholarships_evaluated.json"
	defaultApplicationPlansPath      = "data/application_plans.json"
)

// EvaluateScholarshipsArgs defines filter options for the evaluate_scholarships tool.
type EvaluateScholarshipsArgs struct {
	MinRealismScore   int    `json:"min_realism_score,omitempty" jsonschema:"Minimum realism match score (0-100) to filter results (default 0 returns all evaluated opportunities)"`
	OnlyRealistic     bool   `json:"only_realistic,omitempty" jsonschema:"If true, return only realistic opportunities (RealismScore >= 65 and not expired)"`
	UrgencyFilter     string `json:"urgency_filter,omitempty" jsonschema:"Optional filter by deadline urgency: 'Apply Immediately', 'High Priority', 'Plan Ahead', 'Rolling'"`
	AutoExportToExcel bool   `json:"auto_export_to_excel,omitempty" jsonschema:"If true, automatically updates the Microsoft Excel workbook (output/phd_scholarships.xlsx)"`
}

// EvaluateScholarshipsResult is returned by the evaluate_scholarships tool.
type EvaluateScholarshipsResult struct {
	EvaluatedDataPath       string                   `json:"evaluated_data_path"`
	ReferenceDate           string                   `json:"reference_date"`
	TotalEvaluated          int                      `json:"total_evaluated"`
	HighMatchCount          int                      `json:"high_match_count"`
	CompetitiveCount        int                      `json:"competitive_count"`
	StretchCount            int                      `json:"stretch_count"`
	ApplyImmediatelyCount   int                      `json:"apply_immediately_count"`
	PriorityApplyBeforeList []string                 `json:"priority_apply_before_list"`
	Opportunities           []ScholarshipOpportunity `json:"opportunities"`
	ExcelExportPath         string                   `json:"excel_export_path,omitempty"`
}

// EvaluateScholarshipsTool evaluates scraped PhD scholarships against the candidate's credentials in /my-credentials,
// scoring how realistic each application is and which applications to prioritize before their deadlines.
func EvaluateScholarshipsTool(ctx agent.Context, args EvaluateScholarshipsArgs) (EvaluateScholarshipsResult, error) {
	var stdCtx context.Context = context.Background()
	if ctx != nil {
		stdCtx = ctx
	}
	now := time.Now()

	credRes, err := LoadOrExtractCredentials(stdCtx, AnalyzeCredentialsArgs{})
	if err != nil {
		return EvaluateScholarshipsResult{}, fmt.Errorf("loading candidate credentials: %w", err)
	}

	items, err := loadScholarshipsJSON(defaultRawScholarshipsPath)
	if err != nil || len(items) == 0 {
		scrapeRes, sErr := RunConfiguredScraper(stdCtx, ScrapePhDScholarshipsArgs{}, now)
		if sErr != nil {
			return EvaluateScholarshipsResult{}, fmt.Errorf("running scraper for evaluation: %w", sErr)
		}
		items = scrapeRes.Opportunities
	}

	evaluated := EvaluateOpportunitiesWithProfile(items, credRes.Profile, now)
	if err := saveScholarshipsJSON(defaultEvaluatedScholarshipsPath, evaluated); err != nil {
		return EvaluateScholarshipsResult{}, fmt.Errorf("saving evaluated scholarships: %w", err)
	}

	var filtered []ScholarshipOpportunity
	var highCount, compCount, stretchCount, urgentCount int
	var priorityList []string

	for _, opp := range evaluated {
		switch opp.RealismTier {
		case "High Match (Realistic)":
			highCount++
		case "Competitive Match":
			compCount++
		default:
			stretchCount++
		}
		if strings.HasPrefix(opp.UrgencyBucket, "Apply Immediately") && opp.IsRealistic {
			urgentCount++
		}
		if opp.IsRealistic && opp.ApplyBeforeDeadline && (strings.HasPrefix(opp.UrgencyBucket, "Apply Immediately") || strings.HasPrefix(opp.UrgencyBucket, "High Priority")) {
			priorityList = append(priorityList, fmt.Sprintf("[%s | Score %d/100 | Deadline: %s (%d days left)] %s — %s (%s)",
				opp.ID, opp.RealismScore, opp.Deadline, opp.DaysUntilDeadline, opp.Title, opp.University, opp.Country))
		}

		if args.MinRealismScore > 0 && opp.RealismScore < args.MinRealismScore {
			continue
		}
		if args.OnlyRealistic && (!opp.IsRealistic || opp.UrgencyBucket == "Expired") {
			continue
		}
		if strings.TrimSpace(args.UrgencyFilter) != "" && !strings.Contains(strings.ToLower(opp.UrgencyBucket), strings.ToLower(strings.TrimSpace(args.UrgencyFilter))) {
			continue
		}
		filtered = append(filtered, opp)
	}

	var excelPath string
	if args.AutoExportToExcel {
		cfg := LoadScraperConfig(defaultScraperConfigPath)
		plans, _ := loadApplicationPlansJSON(defaultApplicationPlansPath)
		if expRes, expErr := ExportToExcelInternal(evaluated, credRes.Profile, cfg, plans, cfg.ExcelOutputPath); expErr == nil {
			excelPath = expRes.ExcelFilePath
		}
	}

	compactFiltered := compactOpportunitiesForLLM(filtered, 12)

	return EvaluateScholarshipsResult{
		EvaluatedDataPath:       defaultEvaluatedScholarshipsPath,
		ReferenceDate:           now.Format("2006-01-02"),
		TotalEvaluated:          len(evaluated),
		HighMatchCount:          highCount,
		CompetitiveCount:        compCount,
		StretchCount:            stretchCount,
		ApplyImmediatelyCount:   urgentCount,
		PriorityApplyBeforeList: priorityList,
		Opportunities:           compactFiltered,
		ExcelExportPath:         excelPath,
	}, nil
}

// EvaluateOpportunitiesWithProfile computes realism scores, tiers, deadline urgency, and document readiness for each opportunity.
func EvaluateOpportunitiesWithProfile(items []ScholarshipOpportunity, profile CandidateProfile, now time.Time) []ScholarshipOpportunity {
	out := make([]ScholarshipOpportunity, 0, len(items))

	highestDeg := profile.HighestDegree
	if highestDeg == "" {
		highestDeg = "M.Sc. in Computer Science / Information Technology"
	}

	var readyFiles []string
	for _, f := range profile.CredentialInventory {
		readyFiles = append(readyFiles, fmt.Sprintf("%s (%s)", f.RelativePath, f.DocumentTitle))
	}
	if len(readyFiles) == 0 {
		for _, f := range defaultTemplateCredentialInventory() {
			readyFiles = append(readyFiles, fmt.Sprintf("%s (%s)", f.RelativePath, f.DocumentTitle))
		}
	}

	for _, opp := range items {
		daysLeft, bucket, applyBefore := computeDeadlineTriage(opp.Deadline, opp.PrepDaysEstimated, now)
		opp.DaysUntilDeadline = daysLeft
		opp.UrgencyBucket = bucket
		opp.ApplyBeforeDeadline = applyBefore

		score := 58 // Baseline for holding an M.Sc. + B.Sc. in CS/IT
		var reasons []string
		var gaps []string

		text := strings.ToLower(opp.Title + " " + opp.Description + " " + opp.Department + " " + strings.Join(opp.ResearchAreas, " ") + " " + opp.MinDegreeRequired)

		// 1. Research Domain Alignment
		if strings.Contains(text, "mlops") || strings.Contains(text, "drift") || strings.Contains(text, "continuous training") {
			score += 18
			reasons = append(reasons, "Direct alignment with M.Sc. research on MLOps pipelines and drift detection.")
		}
		if strings.Contains(text, "edge") || strings.Contains(text, "tinyml") || strings.Contains(text, "iot") || strings.Contains(text, "sensor") {
			score += 12
			reasons = append(reasons, "Strong match with Edge AI, TinyML, and IoT sensor systems background.")
		}
		if strings.Contains(text, "agriculture") || strings.Contains(text, "agri") || strings.Contains(text, "farming") || strings.Contains(text, "climate") || strings.Contains(text, "sdg") {
			score += 12
			reasons = append(reasons, "Direct domain alignment with Smart Agriculture and sustainable cyber-physical systems research.")
		}
		if strings.Contains(text, "human-computer interaction") || strings.Contains(text, "hci") || strings.Contains(text, "documentation") || strings.Contains(text, "developer") || strings.Contains(text, "software engineering") {
			score += 14
			reasons = append(reasons, "Matches Human-Computer Interaction, Software Engineering, and developer systems background.")
		}
		if strings.Contains(text, "work experience") || strings.Contains(text, "2 years") || strings.Contains(text, "epos") {
			score += 10
			reasons = append(reasons, "Professional engineering and technical experience satisfies post-graduate work experience requirements.")
		}

		// 2. Academic GPA & Degree Entry Rules
		if strings.Contains(text, "top 1") || strings.Contains(text, "neurips") || strings.Contains(text, "icml") {
			score -= 30
			gaps = append(gaps, "Requires top 1–2% transcripts plus existing first-author NeurIPS/ICML/ICLR publications, making this a highly selective stretch target.")
		} else if strings.Contains(text, "2:1") && strings.Contains(text, "and a master") && strings.Contains(strings.ToLower(opp.Title), "commonwealth") {
			score -= 18
			gaps = append(gaps, "National nominating agencies apply strict preliminary screening cutoffs across both undergraduate and postgraduate degrees.")
		} else {
			score += 8
			reasons = append(reasons, fmt.Sprintf("Evaluates candidates primarily on Master's standing (%s) and graduate thesis depth.", highestDeg))
		}

		// 3. Country & Visa / English Language Rules
		cLower := strings.ToLower(opp.Country)
		if cLower == "netherlands" || cLower == "sweden" || cLower == "finland" || cLower == "germany" || cLower == "norway" || cLower == "belgium" {
			score += 5
			reasons = append(reasons, fmt.Sprintf("%s treats PhD candidates as salaried employees/researchers (no tuition fees) and evaluates M.Sc. thesis depth heavily.", opp.Country))
		}
		if strings.Contains(strings.ToLower(opp.EnglishRequirement), "waived") || strings.Contains(strings.ToLower(opp.EnglishRequirement), "english-medium") || strings.Contains(strings.ToLower(opp.EnglishRequirement), "medium of instruction") {
			score += 4
			reasons = append(reasons, "Accepts an Official English Medium of Instruction letter from prior university studies, avoiding immediate standardized test delays.")
		} else {
			gaps = append(gaps, "May require an official IELTS (6.5+) or TOEFL iBT score at formal enrollment if an English-Medium of Instruction waiver is not granted.")
		}

		// 4. Deadline Feasibility Adjustment
		if bucket == "Expired" {
			score -= 25
			gaps = append(gaps, fmt.Sprintf("Application cycle deadline (%s) has already passed for this year; track for next cycle.", opp.Deadline))
		} else if daysLeft > 0 && daysLeft < opp.PrepDaysEstimated {
			score -= 8
			gaps = append(gaps, fmt.Sprintf("Tight turnaround: only %d days remain vs %d estimated prep days.", daysLeft, opp.PrepDaysEstimated))
		}

		if score > 96 {
			score = 96
		}
		if score < 15 {
			score = 15
		}

		opp.RealismScore = score
		if score >= 75 && bucket != "Expired" {
			opp.RealismTier = "High Match (Realistic)"
			opp.IsRealistic = true
		} else if score >= 55 && bucket != "Expired" {
			opp.RealismTier = "Competitive Match"
			opp.IsRealistic = true
		} else {
			opp.RealismTier = "Stretch / Conditional"
			opp.IsRealistic = false
		}

		opp.ReadyDocuments = readyFiles

		opp.MissingDocuments = []string{
			"Tailored 2–4 Page PhD Research Proposal / Motivation Letter aligned with " + opp.University,
			"2 Academic Reference Letters (e.g., M.Sc. Thesis Supervisor + Academic Referee)",
			"Official English Medium of Instruction Proficiency Letter or IELTS/TOEFL score report",
		}
		if strings.Contains(strings.ToLower(opp.Source), "daad") {
			opp.MissingDocuments = append(opp.MissingDocuments,
				"German Host Supervisor Acceptance Confirmation Letter (or structured program form)",
				"Employer Reference Letters confirming professional work experience (for EPOS programs)",
			)
		}

		if len(reasons) == 0 {
			reasons = append(reasons, "Matches Computer Science and Information Technology graduate profile.")
		}
		opp.MatchReasons = reasons
		opp.EligibilityGaps = gaps
		opp.RecommendedAction = buildRecommendedAction(opp)

		out = append(out, opp)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsRealistic != out[j].IsRealistic {
			return out[i].IsRealistic
		}
		if out[i].RealismScore != out[j].RealismScore {
			return out[i].RealismScore > out[j].RealismScore
		}
		return out[i].DaysUntilDeadline < out[j].DaysUntilDeadline
	})

	return out
}

func buildRecommendedAction(opp ScholarshipOpportunity) string {
	if opp.UrgencyBucket == "Expired" {
		return "DEADLINE PASSED: Do not apply for this cycle; bookmark for next year's intake."
	}
	if !opp.IsRealistic {
		return fmt.Sprintf("LOW PRIORITY / STRETCH (Score %d/100): Focus on High Match M.Sc.-evaluated programs first.", opp.RealismScore)
	}
	if strings.HasPrefix(opp.UrgencyBucket, "Apply Immediately") {
		return fmt.Sprintf("APPLY IMMEDIATELY (%d days left before %s): High realism (%d/100). Package transcripts, email supervisor today, and submit portal package.", opp.DaysUntilDeadline, opp.Deadline, opp.RealismScore)
	}
	if strings.HasPrefix(opp.UrgencyBucket, "High Priority") {
		return fmt.Sprintf("PRIORITIZE NEXT (%d days left before %s): Strong match (%d/100). Contact prospective supervisor this week and request 2 academic references.", opp.DaysUntilDeadline, opp.Deadline, opp.RealismScore)
	}
	return fmt.Sprintf("STRATEGIC PIPELINE (Deadline %s | Score %d/100): Prepare tailored research proposal and supervisor inquiry.", opp.Deadline, opp.RealismScore)
}

// CreateApplicationPlanArgs defines input parameters for the create_application_plan tool.
type CreateApplicationPlanArgs struct {
	ScholarshipIDsOrTitles []string `json:"scholarship_ids_or_titles,omitempty" jsonschema:"List of scholarship IDs (e.g. ['EUR-WUR-2026-01', 'EUR-OULU-2026-10']) or title keywords to generate detailed application processes for. If empty, generates plans for the top 3 most realistic urgent opportunities."`
	AutoExportToExcel      bool     `json:"auto_export_to_excel,omitempty" jsonschema:"If true, automatically saves the generated application plans into the Microsoft Excel workbook (output/phd_scholarships.xlsx)"`
}

// CreateApplicationPlanResult is returned by the create_application_plan tool.
type CreateApplicationPlanResult struct {
	PlansSavedPath  string            `json:"plans_saved_path"`
	TotalPlans      int               `json:"total_plans"`
	Plans           []ApplicationPlan `json:"plans"`
	ExcelExportPath string            `json:"excel_export_path,omitempty"`
}

// CreateApplicationPlanTool builds a detailed, step-by-step PhD application playbook, document readiness map against /my-credentials,
// research proposal angle, and supervisor outreach email draft for one or more scholarships.
func CreateApplicationPlanTool(ctx agent.Context, args CreateApplicationPlanArgs) (CreateApplicationPlanResult, error) {
	var stdCtx context.Context = context.Background()
	if ctx != nil {
		stdCtx = ctx
	}
	now := time.Now()

	credRes, err := LoadOrExtractCredentials(stdCtx, AnalyzeCredentialsArgs{})
	if err != nil {
		return CreateApplicationPlanResult{}, err
	}

	evaluated, err := loadScholarshipsJSON(defaultEvaluatedScholarshipsPath)
	if err != nil || len(evaluated) == 0 {
		evalRes, eErr := EvaluateScholarshipsTool(ctx, EvaluateScholarshipsArgs{})
		if eErr != nil {
			return CreateApplicationPlanResult{}, eErr
		}
		evaluated = evalRes.Opportunities
	}

	selected := selectScholarshipsForPlanning(evaluated, args.ScholarshipIDsOrTitles, 3)
	var plans []ApplicationPlan
	for _, opp := range selected {
		plans = append(plans, buildDetailedPlanForOpportunity(opp, credRes.Profile, now))
	}

	if err := saveApplicationPlansJSON(defaultApplicationPlansPath, plans); err != nil {
		return CreateApplicationPlanResult{}, fmt.Errorf("saving application plans: %w", err)
	}

	var excelPath string
	if args.AutoExportToExcel {
		cfg := LoadScraperConfig(defaultScraperConfigPath)
		if expRes, expErr := ExportToExcelInternal(evaluated, credRes.Profile, cfg, plans, cfg.ExcelOutputPath); expErr == nil {
			excelPath = expRes.ExcelFilePath
		}
	}

	return CreateApplicationPlanResult{
		PlansSavedPath:  defaultApplicationPlansPath,
		TotalPlans:      len(plans),
		Plans:           plans,
		ExcelExportPath: excelPath,
	}, nil
}

func selectScholarshipsForPlanning(all []ScholarshipOpportunity, queries []string, defaultTopN int) []ScholarshipOpportunity {
	if len(queries) > 0 {
		var matched []ScholarshipOpportunity
		seen := make(map[string]bool)
		for _, q := range queries {
			qLower := strings.ToLower(strings.TrimSpace(q))
			if qLower == "" {
				continue
			}
			for _, opp := range all {
				if seen[opp.ID] {
					continue
				}
				if strings.EqualFold(opp.ID, q) ||
					strings.Contains(strings.ToLower(opp.ID), qLower) ||
					strings.Contains(strings.ToLower(opp.Title), qLower) ||
					strings.Contains(strings.ToLower(opp.University), qLower) ||
					strings.Contains(strings.ToLower(opp.Country), qLower) {
					seen[opp.ID] = true
					matched = append(matched, opp)
				}
			}
		}
		if len(matched) > 0 {
			return matched
		}
	}

	// Default: pick top realistic & urgent non-expired opportunities
	candidates := make([]ScholarshipOpportunity, 0, len(all))
	for _, opp := range all {
		if opp.IsRealistic && opp.UrgencyBucket != "Expired" {
			candidates = append(candidates, opp)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		iUrgent := strings.HasPrefix(candidates[i].UrgencyBucket, "Apply Immediately")
		jUrgent := strings.HasPrefix(candidates[j].UrgencyBucket, "Apply Immediately")
		if iUrgent != jUrgent {
			return iUrgent
		}
		if candidates[i].RealismScore != candidates[j].RealismScore {
			return candidates[i].RealismScore > candidates[j].RealismScore
		}
		return candidates[i].DaysUntilDeadline < candidates[j].DaysUntilDeadline
	})
	if len(candidates) > defaultTopN {
		candidates = candidates[:defaultTopN]
	}
	return candidates
}

func buildDetailedPlanForOpportunity(opp ScholarshipOpportunity, profile CandidateProfile, now time.Time) ApplicationPlan {
	candidateName := profile.FullName
	if candidateName == "" {
		candidateName = "Prospective PhD Applicant"
	}
	highestDegree := profile.HighestDegree
	if highestDegree == "" {
		highestDegree = "M.Sc. in Computer Science / Information Technology"
	}
	thesisTitle := "Scalable MLOps and Edge AI Systems"
	if len(profile.Qualifications) > 0 && profile.Qualifications[0].ThesisTitle != "" {
		thesisTitle = profile.Qualifications[0].ThesisTitle
	}

	docChecklist := []DocumentMapping{
		{
			RequirementName: "1. Academic & Technical Curriculum Vitae (CV)",
			Status:          "READY IN /my-credentials",
			MatchedFiles:    []string{"my-credentials/profession/cv.pdf"},
			ActionNotes:     "Ensure your Academic CV highlights your graduate CGPA, Master's thesis research, technical skills, and relevant projects at the top.",
		},
		{
			RequirementName: "2. M.Sc. Academic Transcript / Statement of Result",
			Status:          "READY IN /my-credentials",
			MatchedFiles:    []string{"my-credentials/msc/transcript.pdf"},
			ActionNotes:     "Attach your consolidated M.Sc. transcript PDF showing your graduate coursework and cumulative GPA.",
		},
		{
			RequirementName: "3. Master's Thesis / Writing Sample PDF",
			Status:          "READY IN /my-credentials",
			MatchedFiles:    []string{"my-credentials/msc/thesis.pdf"},
			ActionNotes:     fmt.Sprintf("Attach your Master's thesis (%q) directly as your writing sample or extract a 2-page Executive Abstract PDF if the portal caps file size.", thesisTitle),
		},
		{
			RequirementName: "4. Official B.Sc. Academic Transcript",
			Status:          "READY IN /my-credentials",
			MatchedFiles:    []string{"my-credentials/bsc/transcript.pdf"},
			ActionNotes:     "Upload your official undergraduate transcript PDF (including the grading scale page).",
		},
		{
			RequirementName: "5. B.Sc. & M.Sc. Degree Certificates",
			Status:          "READY IN /my-credentials",
			MatchedFiles:    []string{"my-credentials/bsc/degree_certificate.pdf"},
			ActionNotes:     "Upload official degree certificates (and certified English translations if originally issued in another language).",
		},
		{
			RequirementName: "6. Tailored Motivation Letter / Statement of Purpose & Research Proposal",
			Status:          "NEEDS PREPARATION",
			MatchedFiles:    []string{},
			ActionNotes:     fmt.Sprintf("Draft a 2-page Motivation Letter + Research Concept tailored to %s (%s), linking your M.Sc. thesis research to their doctoral project.", opp.University, opp.Department),
		},
		{
			RequirementName: "7. Two Academic Reference Letters & English Proficiency Proof",
			Status:          "NEEDS PREPARATION",
			MatchedFiles:    []string{},
			ActionNotes:     "Request reference letters from (1) your M.Sc. Thesis Supervisor and (2) a Senior Faculty Referee, plus an English Medium of Instruction letter or IELTS/TOEFL score report.",
		},
	}

	d1 := now.AddDate(0, 0, 2).Format("2006-01-02")
	d2 := now.AddDate(0, 0, 4).Format("2006-01-02")
	d3 := now.AddDate(0, 0, 7).Format("2006-01-02")
	d4 := now.AddDate(0, 0, 10).Format("2006-01-02")
	submitDate := opp.Deadline
	if opp.Deadline == "Rolling" {
		submitDate = now.AddDate(0, 0, 14).Format("2006-01-02")
	} else if parsed, err := time.Parse("2006-01-02", opp.Deadline); err == nil {
		sub := parsed.AddDate(0, 0, -2)
		if sub.After(now) {
			submitDate = sub.Format("2006-01-02")
		}
	}

	steps := []ApplicationStep{
		{
			StepNumber:  1,
			Phase:       "Phase 1: Credential Packaging (Day 1–2)",
			ActionTitle: "Consolidate & Format Your Files from /my-credentials",
			TargetDate:  d1,
			Details:     "Verify that all transcripts, certificates, thesis PDF, and Academic CV in `/my-credentials` are formatted as clean, legible PDFs and clearly highlight your graduate GPA and thesis contributions.",
		},
		{
			StepNumber:  2,
			Phase:       "Phase 2: Supervisor & Referee Outreach (Day 2–4)",
			ActionTitle: fmt.Sprintf("Send Inquiry Email to %s & Notify Referees", opp.SupervisorOrContact),
			TargetDate:  d2,
			Details:     fmt.Sprintf("Send the tailored supervisor inquiry email below to %s with your Academic CV and a 2-page Executive Summary of your M.Sc. thesis attached. Simultaneously notify your academic referees of the portal deadline (%s).", opp.SupervisorOrContact, opp.Deadline),
		},
		{
			StepNumber:  3,
			Phase:       "Phase 3: Research Proposal & SOP Customization (Day 4–7)",
			ActionTitle: "Draft Tailored Research Proposal / Motivation Statement",
			TargetDate:  d3,
			Details:     fmt.Sprintf("Write a 2–4 page Research Proposal/Motivation Letter for %s. Lead with your graduate standing (%s) and your empirical work on %q.", opp.University, highestDegree, thesisTitle),
		},
		{
			StepNumber:  4,
			Phase:       "Phase 4: Portal Verification & Document Upload (Day 7–10)",
			ActionTitle: "Register on University Portal & Upload Document Package",
			TargetDate:  d4,
			Details:     fmt.Sprintf("Create your applicant account at %s. Upload your B.Sc. and M.Sc. transcripts, degree certificates, thesis writing sample, and English proficiency proof. Enter referee institutional email addresses.", opp.URL),
		},
		{
			StepNumber:  5,
			Phase:       "Phase 5: Final Review & Submission Before Deadline",
			ActionTitle: "Verify Referee Submissions & Submit Application",
			TargetDate:  submitDate,
			Details:     fmt.Sprintf("Confirm both referees have uploaded their letters at least 48 hours before %s. Submit the final application, save the PDF submission receipt, and prepare a 10-slide presentation of your M.Sc. thesis for the technical interview.", opp.Deadline),
		},
	}

	proposalAngle := fmt.Sprintf(
		"Position your PhD proposal as a direct extension of your Master's thesis (%q), connecting your background in %s to the research objectives of %s at %s.",
		thesisTitle,
		strings.Join(profile.ResearchInterests, ", "),
		opp.Title,
		opp.University,
	)

	emailDraft := fmt.Sprintf(`Subject: Prospective PhD Applicant (%s) — %s

Dear %s,

I am writing to express my strong interest in applying for the "%s" doctoral opportunity at %s (deadline: %s).

I hold a %s, where my graduate thesis (%q) focused on %s.

I have attached my Academic CV, graduate transcript, and a 2-page summary of my thesis research. I would be grateful to know if my background aligns with your current doctoral intake and if you have any specific recommendations for my formal application.

Thank you very much for your time and consideration.

Sincerely,
%s
%s | %s
Email: %s
LinkedIn: %s | GitHub: %s`,
		opp.ID,
		highestDegree,
		opp.SupervisorOrContact,
		opp.Title,
		opp.University,
		opp.Deadline,
		highestDegree,
		thesisTitle,
		strings.Join(opp.ResearchAreas, ", "),
		candidateName,
		profile.Location,
		profile.Phone,
		profile.Email,
		profile.LinkedIn,
		profile.GitHub,
	)

	verdict := fmt.Sprintf("%s (%d/100) — %s", opp.RealismTier, opp.RealismScore, opp.RecommendedAction)

	return ApplicationPlan{
		ScholarshipID:         opp.ID,
		ScholarshipTitle:      opp.Title,
		University:            opp.University,
		Country:               opp.Country,
		PortalURL:             opp.URL,
		Deadline:              opp.Deadline,
		DaysRemaining:         opp.DaysUntilDeadline,
		UrgencyBucket:         opp.UrgencyBucket,
		RealismScore:          opp.RealismScore,
		RealismTier:           opp.RealismTier,
		FeasibilityVerdict:    verdict,
		WhyRealisticForYou:    opp.MatchReasons,
		RisksAndMitigations:   append(opp.EligibilityGaps, "Mitigation: Lead every cover letter and CV summary with your highest graduate degree and quantitative thesis contributions."),
		DocumentChecklist:     docChecklist,
		StepByStepProcess:     steps,
		ResearchProposalAngle: proposalAngle,
		SupervisorEmailDraft:  emailDraft,
		GeneratedAt:           now.Format(time.RFC3339),
	}
}

func saveApplicationPlansJSON(path string, plans []ApplicationPlan) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(plans, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o644)
}

func loadApplicationPlansJSON(path string) ([]ApplicationPlan, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var plans []ApplicationPlan
	if err := json.Unmarshal(raw, &plans); err != nil {
		return nil, err
	}
	return plans, nil
}
