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
	"google.golang.org/genai"
)

const (
	defaultCredentialsDir     = "my-credentials"
	defaultProfilePath        = "data/candidate_profile.json"
	defaultExampleProfilePath = "config/candidate_profile.example.json"
)

// AnalyzeCredentialsArgs defines input arguments for the analyze_credentials tool.
type AnalyzeCredentialsArgs struct {
	CredentialsDir      string `json:"credentials_dir,omitempty" jsonschema:"Optional path to the credentials directory (defaults to my-credentials)"`
	ForceRefresh        bool   `json:"force_refresh,omitempty" jsonschema:"If true, re-scans the credentials folder and rebuilds data/candidate_profile.json"`
	InspectSpecificFile string `json:"inspect_specific_file,omitempty" jsonschema:"Optional relative path inside my-credentials (e.g. 'msc/thesis.pdf' or 'bsc/transcript.pdf') to run live Gemini multimodal inspection on"`
}

// AnalyzeCredentialsResult is returned by the analyze_credentials tool.
type AnalyzeCredentialsResult struct {
	ProfilePath          string           `json:"profile_path"`
	TotalFilesDiscovered int              `json:"total_files_discovered"`
	Profile              CandidateProfile `json:"profile"`
	FileInspectionNotes  string           `json:"file_inspection_notes,omitempty"`
}

// AnalyzeCredentialsTool scans /my-credentials, extracts the candidate's academic and professional
// profile (with optional live Gemini multimodal inspection), and caches it in data/candidate_profile.json.
func AnalyzeCredentialsTool(ctx agent.Context, args AnalyzeCredentialsArgs) (AnalyzeCredentialsResult, error) {
	var stdCtx context.Context = context.Background()
	if ctx != nil {
		stdCtx = ctx
	}
	return LoadOrExtractCredentials(stdCtx, args)
}

// LoadOrExtractCredentials loads the cached profile or extracts it from the my-credentials directory.
func LoadOrExtractCredentials(ctx context.Context, args AnalyzeCredentialsArgs) (AnalyzeCredentialsResult, error) {
	credDir := strings.TrimSpace(args.CredentialsDir)
	if credDir == "" {
		credDir = defaultCredentialsDir
	}

	if !args.ForceRefresh && args.InspectSpecificFile == "" {
		if cached, err := readCachedProfile(defaultProfilePath); err == nil && cached.FullName != "" {
			if ctx != nil {
				if st := stateFromContext(ctx); st != nil {
					_ = st.Set("candidate_profile", cached)
				}
			}
			return AnalyzeCredentialsResult{
				ProfilePath:          defaultProfilePath,
				TotalFilesDiscovered: len(cached.CredentialInventory),
				Profile:              cached,
			}, nil
		}
	}

	// Ensure credentials directory exists so users cloning the template can run out of the box.
	if _, err := os.Stat(credDir); os.IsNotExist(err) {
		_ = os.MkdirAll(credDir, 0o755)
	}

	inventory, err := scanCredentialsDirectory(credDir)
	if err != nil {
		return AnalyzeCredentialsResult{}, fmt.Errorf("scanning credentials directory %q: %w", credDir, err)
	}

	profile := buildCandidateProfileTemplate(inventory)

	var inspectionNotes string
	if args.InspectSpecificFile != "" {
		note, mErr := inspectCredentialWithGemini(ctx, credDir, args.InspectSpecificFile)
		if mErr != nil {
			inspectionNotes = fmt.Sprintf("Multimodal live call note: %v", mErr)
		} else {
			inspectionNotes = note
			profile.MultimodalEnriched = true
		}
	}

	if err := saveCandidateProfile(defaultProfilePath, profile); err != nil {
		return AnalyzeCredentialsResult{}, fmt.Errorf("saving candidate profile: %w", err)
	}

	if ctx != nil {
		if st := stateFromContext(ctx); st != nil {
			_ = st.Set("candidate_profile", profile)
		}
	}

	return AnalyzeCredentialsResult{
		ProfilePath:          defaultProfilePath,
		TotalFilesDiscovered: len(inventory),
		Profile:              profile,
		FileInspectionNotes:  inspectionNotes,
	}, nil
}

func stateFromContext(ctx context.Context) interface {
	Set(string, any) error
} {
	if actx, ok := ctx.(agent.Context); ok && actx != nil {
		return actx.State()
	}
	return nil
}

func scanCredentialsDirectory(credDir string) ([]CredentialFile, error) {
	info, err := os.Stat(credDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", credDir)
	}

	var files []CredentialFile

	err = filepath.Walk(credDir, func(path string, fi os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if fi.IsDir() {
			return nil
		}
		if strings.HasPrefix(fi.Name(), ".") {
			return nil
		}

		rel, err := filepath.Rel(credDir, path)
		if err != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)

		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(fi.Name()), "."))
		category := "general"
		parts := strings.Split(rel, "/")
		if len(parts) > 1 {
			category = parts[0]
		}

		docTitle, summary, usage := inferCredentialMetadata(fi.Name(), category, ext)

		files = append(files, CredentialFile{
			RelativePath:    filepath.ToSlash(filepath.Join(credDir, rel)),
			Category:        category,
			FileType:        ext,
			SizeBytes:       fi.Size(),
			DocumentTitle:   docTitle,
			VerifiedSummary: summary,
			UsageInPhDApp:   usage,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].RelativePath < files[j].RelativePath
	})
	return files, nil
}

func inferCredentialMetadata(filename, category, ext string) (title, summary, usage string) {
	lower := strings.ToLower(filename)
	switch {
	case strings.Contains(lower, "cv") || strings.Contains(lower, "resume"):
		return "Curriculum Vitae — " + filename,
			"Academic and professional Curriculum Vitae discovered in /my-credentials.",
			"Attach as primary Academic/Professional CV."
	case strings.Contains(lower, "thesis") || strings.Contains(lower, "dissertation") || (category == "msc" && ext == "pdf"):
		return "Graduate Thesis / Writing Sample — " + filename,
			"Master's thesis or academic research document discovered in /my-credentials.",
			"Attach as Writing Sample / Master's Thesis PDF."
	case strings.Contains(lower, "transcript") || strings.Contains(lower, "result"):
		return fmt.Sprintf("Academic Transcript / Statement of Result (%s) — %s", strings.ToUpper(category), filename),
			fmt.Sprintf("Official academic transcript or grade statement in category %q.", category),
			"Attach as Official Academic Transcript for graduate admissions."
	case strings.Contains(lower, "cert") || strings.Contains(lower, "degree") || strings.Contains(lower, "diploma"):
		return fmt.Sprintf("Degree / Qualification Certificate (%s) — %s", strings.ToUpper(category), filename),
			fmt.Sprintf("Degree or qualification certificate in category %q.", category),
			"Attach as Official Degree Certificate."
	default:
		return filename,
			fmt.Sprintf("Credential document (%s) in category %q.", strings.ToUpper(ext), category),
			"Supporting academic or professional credential for PhD application."
	}
}

func buildCandidateProfileTemplate(inventory []CredentialFile) CandidateProfile {
	// Load from config/candidate_profile.example.json if present so users can customize their baseline profile easily.
	for _, candidatePath := range []string{defaultExampleProfilePath, filepath.Join("..", defaultExampleProfilePath)} {
		if base, err := readCachedProfile(candidatePath); err == nil && base.FullName != "" {
			if len(inventory) > 0 {
				base.CredentialInventory = inventory
			} else if len(base.CredentialInventory) == 0 {
				base.CredentialInventory = defaultTemplateCredentialInventory()
			}
			base.ExtractedAt = time.Now().Format(time.RFC3339)
			return base
		}
	}

	if len(inventory) == 0 {
		inventory = defaultTemplateCredentialInventory()
	}

	return CandidateProfile{
		FullName:      "Jane Doe",
		DateOfBirth:   "1998-04-15",
		Nationality:   "International Applicant",
		Location:      "Remote / Global",
		Email:         "jane.doe@example.com",
		Phone:         "+1 555-010-9999",
		LinkedIn:      "https://linkedin.com/in/your-profile",
		GitHub:        "https://github.com/your-username",
		HighestDegree: "M.Sc. in Computer Science / Information Technology",
		Qualifications: []DegreeQualification{
			{
				Degree:         "Master of Science (M.Sc.)",
				Field:          "Computer Science / Information Technology",
				Institution:    "Example State University",
				Location:       "City, Country",
				AwardDate:      "2026-06",
				MatricNumber:   "MSC-2026-001",
				CGPA:           "4.50 / 5.00 (Distinction)",
				Classification: "Distinction / First-Class Postgraduate Standing",
				KeyCourses: []string{
					"Machine Learning & Artificial Intelligence",
					"Distributed Systems & Cloud Computing",
					"Computational Research Methods",
					"Human-Computer Interaction",
				},
				ThesisTitle:   "Scalable Machine Learning Operations (MLOps) and Drift Detection in Edge Computing Environments",
				ThesisSummary: "Master's thesis investigating automated model monitoring, drift detection, and resource-constrained inference across distributed edge-cloud pipelines.",
				EvidenceFiles: []string{
					"my-credentials/msc/thesis.pdf",
					"my-credentials/msc/transcript.pdf",
				},
			},
			{
				Degree:         "Bachelor of Science (B.Sc.)",
				Field:          "Computer Science",
				Institution:    "Example University of Technology",
				Location:       "City, Country",
				AwardDate:      "2022-07",
				MatricNumber:   "BSC-2022-001",
				CGPA:           "3.70 / 5.00",
				Classification: "Honours",
				KeyCourses: []string{
					"Data Structures & Algorithms",
					"Operating Systems",
					"Software Engineering",
					"Computer Networks",
				},
				EvidenceFiles: []string{
					"my-credentials/bsc/transcript.pdf",
					"my-credentials/bsc/degree_certificate.pdf",
				},
			},
		},
		ResearchInterests: []string{
			"Machine Learning Operations (MLOps) & Continuous Training Pipelines",
			"Edge AI, TinyML & Resource-Constrained IoT Systems",
			"Data & Concept Drift Detection",
			"Smart Agriculture & Cyber-Physical Systems",
			"Distributed Systems & Cloud-Edge Continuum",
			"Human-Computer Interaction (HCI) & Software Engineering",
		},
		TechnicalSkills: []string{
			"ML & Cloud AI: Python, PyTorch, TensorFlow Lite Micro, Vertex AI, Kubeflow",
			"Edge & Embedded IoT: ESP32, Embedded C/C++, Sensor Telemetry",
			"Software Engineering: Go, TypeScript, REST APIs, Docker, Linux, Git",
		},
		WorkExperience: []string{
			"Research / Software Engineer (2023–Present): Designed and documented production APIs, ML data pipelines, and developer tooling.",
		},
		NotableProjects: []string{
			"M.Sc. Thesis Project: Autonomous Drift Detection & Remediation Pipeline for Edge AI Systems.",
		},
		AcademicStrengths: []string{
			"Strong postgraduate academic standing (M.Sc. Distinction) with a quantitative research thesis.",
			"Hands-on experience combining machine learning systems, edge/IoT computing, and software engineering.",
		},
		StrategicNotes: []string{
			"Place your academic transcripts, degree certificates, thesis PDF, and CV inside the /my-credentials directory, or customize config/candidate_profile.example.json.",
			"Prioritize PhD programs that align with your M.Sc. thesis topic and research interests.",
		},
		CredentialInventory: inventory,
		ExtractedAt:         time.Now().Format(time.RFC3339),
	}
}

func defaultTemplateCredentialInventory() []CredentialFile {
	return []CredentialFile{
		{
			RelativePath:    "my-credentials/profession/cv.pdf",
			Category:        "profession",
			FileType:        "pdf",
			DocumentTitle:   "Academic & Professional Curriculum Vitae (Template Placeholder)",
			VerifiedSummary: "Add your CV to my-credentials/profession/cv.pdf",
			UsageInPhDApp:   "Attach as primary Academic/Professional CV.",
		},
		{
			RelativePath:    "my-credentials/msc/thesis.pdf",
			Category:        "msc",
			FileType:        "pdf",
			DocumentTitle:   "Master's Thesis PDF (Template Placeholder)",
			VerifiedSummary: "Add your M.Sc. thesis or writing sample to my-credentials/msc/thesis.pdf",
			UsageInPhDApp:   "Attach as Writing Sample / Master's Thesis PDF.",
		},
		{
			RelativePath:    "my-credentials/msc/transcript.pdf",
			Category:        "msc",
			FileType:        "pdf",
			DocumentTitle:   "M.Sc. Official Transcript (Template Placeholder)",
			VerifiedSummary: "Add your M.Sc. transcript to my-credentials/msc/transcript.pdf",
			UsageInPhDApp:   "Attach as Official Graduate Academic Transcript.",
		},
		{
			RelativePath:    "my-credentials/bsc/transcript.pdf",
			Category:        "bsc",
			FileType:        "pdf",
			DocumentTitle:   "B.Sc. Official Transcript (Template Placeholder)",
			VerifiedSummary: "Add your B.Sc. transcript to my-credentials/bsc/transcript.pdf",
			UsageInPhDApp:   "Attach as Official Undergraduate Academic Transcript.",
		},
		{
			RelativePath:    "my-credentials/bsc/degree_certificate.pdf",
			Category:        "bsc",
			FileType:        "pdf",
			DocumentTitle:   "B.Sc. Degree Certificate (Template Placeholder)",
			VerifiedSummary: "Add your B.Sc. certificate to my-credentials/bsc/degree_certificate.pdf",
			UsageInPhDApp:   "Attach as Official Undergraduate Degree Certificate.",
		},
	}
}

func inspectCredentialWithGemini(ctx context.Context, credDir, relFile string) (string, error) {
	cleanRel := filepath.Clean(relFile)
	cleanRel = strings.TrimPrefix(cleanRel, credDir+string(filepath.Separator))
	cleanRel = strings.TrimPrefix(cleanRel, credDir+"/")
	fullPath := filepath.Join(credDir, cleanRel)

	// Ensure path stays within credDir
	absCredDir, err := filepath.Abs(credDir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(fullPath)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(absTarget, absCredDir) {
		return "", fmt.Errorf("file path %q must be inside %q", relFile, credDir)
	}

	data, err := os.ReadFile(absTarget)
	if err != nil {
		return "", err
	}

	mimeType := "application/pdf"
	ext := strings.ToLower(filepath.Ext(absTarget))
	if ext == ".jpg" || ext == ".jpeg" {
		mimeType = "image/jpeg"
	} else if ext == ".png" {
		mimeType = "image/png"
	}

	client, err := newGenAIClient(ctx)
	if err != nil {
		return "", err
	}

	parts := []*genai.Part{
		genai.NewPartFromBytes(data, mimeType),
		genai.NewPartFromText("Extract the key academic or professional facts, grades, dates, and research topics from this credential document for a PhD scholarship application."),
	}
	contents := []*genai.Content{
		genai.NewContentFromParts(parts, genai.RoleUser),
	}

	resp, err := client.Models.GenerateContent(ctx, modelName, contents, nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(resp.Text()), nil
}

func newGenAIClient(ctx context.Context) (*genai.Client, error) {
	if apiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY")); apiKey != "" {
		return genai.NewClient(ctx, &genai.ClientConfig{
			APIKey:  apiKey,
			Backend: genai.BackendGeminiAPI,
		})
	}
	if apiKey := strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")); apiKey != "" {
		return genai.NewClient(ctx, &genai.ClientConfig{
			APIKey:  apiKey,
			Backend: genai.BackendGeminiAPI,
		})
	}
	return genai.NewClient(ctx, &genai.ClientConfig{
		Backend:  genai.BackendVertexAI,
		Project:  os.Getenv("GOOGLE_CLOUD_PROJECT"),
		Location: os.Getenv("GOOGLE_CLOUD_LOCATION"),
	})
}

func readCachedProfile(path string) (CandidateProfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return CandidateProfile{}, err
	}
	var p CandidateProfile
	if err := json.Unmarshal(raw, &p); err != nil {
		return CandidateProfile{}, err
	}
	return p, nil
}

func saveCandidateProfile(path string, profile CandidateProfile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o644)
}
