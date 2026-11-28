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

// CredentialFile represents a single document discovered in the /my-credentials directory.
type CredentialFile struct {
	RelativePath     string `json:"relative_path"`
	Category         string `json:"category"`
	FileType         string `json:"file_type"`
	SizeBytes        int64  `json:"size_bytes"`
	DocumentTitle    string `json:"document_title"`
	VerifiedSummary  string `json:"verified_summary"`
	UsageInPhDApp    string `json:"usage_in_phd_app"`
}

// DegreeQualification captures structured academic history from transcripts and certificates.
type DegreeQualification struct {
	Degree         string   `json:"degree"`
	Field          string   `json:"field"`
	Institution    string   `json:"institution"`
	Location       string   `json:"location"`
	AwardDate      string   `json:"award_date"`
	MatricNumber   string   `json:"matric_number"`
	CGPA           string   `json:"cgpa"`
	Classification string   `json:"classification"`
	KeyCourses     []string `json:"key_courses"`
	ThesisTitle    string   `json:"thesis_title,omitempty"`
	ThesisSummary  string   `json:"thesis_summary,omitempty"`
	EvidenceFiles  []string `json:"evidence_files"`
}

// CandidateProfile stores the structured academic and professional profile extracted from /my-credentials.
type CandidateProfile struct {
	FullName            string                `json:"full_name"`
	DateOfBirth         string                `json:"date_of_birth"`
	Nationality         string                `json:"nationality"`
	Location            string                `json:"location"`
	Email               string                `json:"email"`
	Phone               string                `json:"phone"`
	LinkedIn            string                `json:"linkedin"`
	GitHub              string                `json:"github"`
	HighestDegree       string                `json:"highest_degree"`
	Qualifications      []DegreeQualification `json:"qualifications"`
	ResearchInterests   []string              `json:"research_interests"`
	TechnicalSkills     []string              `json:"technical_skills"`
	WorkExperience      []string              `json:"work_experience"`
	NotableProjects     []string              `json:"notable_projects"`
	AcademicStrengths   []string              `json:"academic_strengths"`
	StrategicNotes      []string              `json:"strategic_notes"`
	CredentialInventory []CredentialFile      `json:"credential_inventory"`
	MultimodalEnriched  bool                  `json:"multimodal_enriched"`
	ExtractedAt         string                `json:"extracted_at"`
}

// ScraperConfig holds adjustable parameters for the PhD scholarship web scraping module.
type ScraperConfig struct {
	Keywords            []string `json:"keywords"`
	ResearchAreas       []string `json:"research_areas"`
	TargetCountries     []string `json:"target_countries"`
	FundingTypes        []string `json:"funding_types"`
	DegreeLevel         string   `json:"degree_level"`
	OnlyOpenDeadlines   bool     `json:"only_open_deadlines"`
	MinDeadlineDays     int      `json:"min_deadline_days"`
	MaxResultsPerSource int      `json:"max_results_per_source"`
	Sources             []string `json:"sources"`
	CustomTargetURLs    []string `json:"custom_target_urls,omitempty"`
	ExcelOutputPath     string   `json:"excel_output_path"`
	UpdatedAt           string   `json:"updated_at"`
}

// ScholarshipOpportunity represents a scraped and evaluated PhD scholarship or funded doctoral position.
type ScholarshipOpportunity struct {
	ID                  string   `json:"id"`
	Title               string   `json:"title"`
	University          string   `json:"university"`
	Department          string   `json:"department"`
	Country             string   `json:"country"`
	Source              string   `json:"source"`
	URL                 string   `json:"url"`
	FundingType         string   `json:"funding_type"`
	StipendAmount       string   `json:"stipend_amount"`
	Deadline            string   `json:"deadline"`
	DaysUntilDeadline   int      `json:"days_until_deadline"`
	UrgencyBucket       string   `json:"urgency_bucket"`
	ApplyBeforeDeadline bool     `json:"apply_before_deadline"`
	PrepDaysEstimated   int      `json:"prep_days_estimated"`
	ResearchAreas       []string `json:"research_areas"`
	MinDegreeRequired   string   `json:"min_degree_required"`
	EnglishRequirement  string   `json:"english_requirement"`
	Description         string   `json:"description"`
	RequiredDocuments   []string `json:"required_documents"`
	SupervisorOrContact string   `json:"supervisor_or_contact"`
	RealismScore        int      `json:"realism_score"`
	RealismTier         string   `json:"realism_tier"`
	IsRealistic         bool     `json:"is_realistic"`
	MatchReasons        []string `json:"match_reasons"`
	EligibilityGaps     []string `json:"eligibility_gaps"`
	ReadyDocuments      []string `json:"ready_documents"`
	MissingDocuments    []string `json:"missing_documents"`
	RecommendedAction   string   `json:"recommended_action"`
	ScrapedAt           string   `json:"scraped_at"`
}

// ApplicationStep defines a single step in a detailed PhD application process.
type ApplicationStep struct {
	StepNumber  int    `json:"step_number"`
	Phase       string `json:"phase"`
	ActionTitle string `json:"action_title"`
	TargetDate  string `json:"target_date"`
	Details     string `json:"details"`
}

// DocumentMapping maps a required application document to files in /my-credentials or marks it as missing.
type DocumentMapping struct {
	RequirementName string   `json:"requirement_name"`
	Status          string   `json:"status"` // "READY IN /my-credentials", "NEEDS PREPARATION", "OPTIONAL / CHECK PORTAL"
	MatchedFiles    []string `json:"matched_files"`
	ActionNotes     string   `json:"action_notes"`
}

// ApplicationPlan contains the comprehensive strategy and checklist for applying to a specific PhD opportunity.
type ApplicationPlan struct {
	ScholarshipID         string            `json:"scholarship_id"`
	ScholarshipTitle      string            `json:"scholarship_title"`
	University            string            `json:"university"`
	Country               string            `json:"country"`
	PortalURL             string            `json:"portal_url"`
	Deadline              string            `json:"deadline"`
	DaysRemaining         int               `json:"days_remaining"`
	UrgencyBucket         string            `json:"urgency_bucket"`
	RealismScore          int               `json:"realism_score"`
	RealismTier           string            `json:"realism_tier"`
	FeasibilityVerdict    string            `json:"feasibility_verdict"`
	WhyRealisticForYou    []string          `json:"why_realistic_for_you"`
	RisksAndMitigations   []string          `json:"risks_and_mitigations"`
	DocumentChecklist     []DocumentMapping `json:"document_checklist"`
	StepByStepProcess     []ApplicationStep `json:"step_by_step_process"`
	ResearchProposalAngle string            `json:"research_proposal_angle"`
	SupervisorEmailDraft  string            `json:"supervisor_email_draft"`
	GeneratedAt           string            `json:"generated_at"`
}
