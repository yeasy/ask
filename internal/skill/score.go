// Package skill provides core skill manipulation and security checking logic.
package skill

import (
	"bytes"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// ScoreGrade represents the trust grade of a skill
type ScoreGrade string

// Score grades from A (best) to F (worst)
const (
	GradeA ScoreGrade = "A" // 90-100: Excellent
	GradeB ScoreGrade = "B" // 80-89: Good
	GradeC ScoreGrade = "C" // 70-79: Acceptable
	GradeD ScoreGrade = "D" // 60-69: Poor
	GradeF ScoreGrade = "F" // 0-59: Fail
)

// Trust score model
//
// The score is computed from one security scan (CheckSafetyWithOptions with
// inline suppressions DISABLED, since the skill author controls them) plus
// SKILL.md metadata and optional publisher information.
//
//	Total = Σ score(c)·weight(c) / Σ weight(c)   over EVALUATED categories
//
//	Category       Weight  Inputs
//	Security        0.45   findings: secret, execution, network, file, scan, custom
//	Transparency    0.20   findings: obfuscation, exfiltration, prompt-injection
//	Quality         0.20   format findings + SKILL.md completeness
//	Publisher       0.15   GitHub signals; when unknown (local skill, install
//	                       gate) the category is NOT evaluated and its weight
//	                       is redistributed, so an unknown publisher is neutral.
//
// Security/Transparency category score = 100 − deductions, floored at 0:
//   - each distinct WARNING rule: −15, plus −2 per additional occurrence
//     (at most −10 extra per rule), so repeated noise cannot dominate but
//     several distinct risky behaviors quickly add up;
//   - INFO findings: −1 each, at most −10 in total.
//
// Hard gates (applied after weighting):
//   - any CRITICAL security/transparency finding → category score 0, grade F,
//     total capped at 59 and the finding listed in ScoreResult.Blockers;
//   - a failed security scan → grade F (fail closed);
//   - any WARNING security finding → at most grade B, and at most grade C for
//     prompt-injection and exfiltration: good metadata must not outweigh them.
//
// Quality score = 100 − (unreadable/missing SKILL.md 50, spec violation 20,
// advisory 5, each)
// − 10 short description (< 40 chars) − 15 near-empty SKILL.md body − 5 no version.
//
// Grades: A ≥ 90, B ≥ 80, C ≥ 70, D ≥ 60, otherwise F.

// Category weights (must sum to 1.0)
const (
	weightSecurity     = 0.45
	weightTransparency = 0.20
	weightQuality      = 0.20
	weightPublisher    = 0.15
)

// Grade score thresholds
const (
	thresholdA = 90
	thresholdB = 80
	thresholdC = 70
	thresholdD = 60
)

// Finding-based deductions
const (
	warningRuleDeduct     = 15.0 // first occurrence of a WARNING rule
	warningRepeatDeduct   = 2.0  // each further occurrence of the same rule
	warningRepeatMaxExtra = 10.0 // cap on repeat deductions per rule
	infoDeductPer         = 1.0
	infoDeductMax         = 10.0
	criticalCapScore      = thresholdD - 1 // any CRITICAL caps the total below D
	warningCapScore       = thresholdA - 1 // any WARNING caps the total below A
	intentCapScore        = thresholdB - 1 // ... below B if it concerns the user's secrets or trust
)

// Quality deductions
const (
	formatBrokenDeduct   = 50.0 // SKILL.md missing or frontmatter unparseable
	formatErrorDeduct    = 20.0 // specification violation (e.g. missing name)
	formatAdvisoryDeduct = 5.0  // advisory (e.g. name differs from directory)
	shortDescDeduct      = 10.0
	emptyBodyDeduct      = 15.0
	noVersionDeduct      = 5.0
	minDescriptionLen    = 40
	minBodyLen           = 50
)

// Publisher scoring parameters
const (
	publisherBaseScore  = 50.0 // Starting score for publisher category
	orgBonus            = 15.0 // Bonus for organization accounts
	starBonusDivisor    = 50.0 // Stars divided by this for bonus
	starBonusMax        = 20.0 // Maximum star bonus
	accountAgeBonusMax  = 10.0 // Maximum account age bonus (1 point per year)
	licensePresentBonus = 5.0  // Bonus for having a license

	// maxSkillFileSize is the maximum SKILL.md size that is parsed (1MB)
	maxSkillFileSize = 1024 * 1024
)

// ScoreCategory represents a scored dimension
type ScoreCategory struct {
	Name    string      `json:"name"`
	Score   float64     `json:"score"`   // 0-100
	Weight  float64     `json:"weight"`  // 0-1.0
	Details string      `json:"details"` // Human-readable explanation
	Deducts []Deduction `json:"deductions,omitempty"`
	// Skipped is true when the category could not be evaluated (e.g. no
	// publisher information). Skipped categories do not affect the total.
	Skipped bool `json:"skipped,omitempty"`
}

// Deduction represents a single score deduction
type Deduction struct {
	Reason string  `json:"reason"`
	Points float64 `json:"points"`
}

// ScoreResult contains the full trust score for a skill
type ScoreResult struct {
	SkillName  string          `json:"skill_name"`
	TotalScore float64         `json:"total_score"` // 0-100 weighted
	Grade      ScoreGrade      `json:"grade"`
	Categories []ScoreCategory `json:"categories"`
	// Blockers explains hard failures (CRITICAL findings, failed scan) that
	// force grade F regardless of the weighted score.
	Blockers []string `json:"blockers,omitempty"`
	// Warnings lists the WARNING security findings, one entry per rule.
	Warnings []string  `json:"warnings,omitempty"`
	Summary  string    `json:"summary"`
	ScoredAt time.Time `json:"scored_at"`
}

// PublisherInfo holds metadata about the skill publisher
type PublisherInfo struct {
	Owner      string
	IsOrg      bool
	RepoStars  int
	AccountAge int // years
	HasLicense bool
	RepoForks  int
}

// GateScanTimeout bounds the security scan behind ScoreSkill (the install
// trust gate). A scan that does not finish is a blocker (fail closed).
var GateScanTimeout = 30 * time.Second

// DisplayScore renders a category score for humans: "85/100", or
// "n/a (unknown, not counted)" for a category excluded from the total.
func (c ScoreCategory) DisplayScore() string {
	if c.Skipped {
		return "n/a (unknown, not counted)"
	}
	return fmt.Sprintf("%.0f/100", c.Score)
}

// ScoreSkill computes a comprehensive trust score for a skill directory.
// It never fails open: if the security scan cannot run, the grade is F.
func ScoreSkill(skillPath string, publisher *PublisherInfo) (*ScoreResult, error) {
	result := &ScoreResult{
		SkillName: filepath.Base(skillPath),
		ScoredAt:  time.Now(),
	}

	check, scanErr := CheckSafetyWithOptions(skillPath, ScanOptions{HonorInline: false, Timeout: GateScanTimeout})
	if check != nil && check.SkillName != "" {
		result.SkillName = check.SkillName
	}

	sec := ScoreCategory{Name: "Security", Weight: weightSecurity}
	trans := ScoreCategory{Name: "Transparency", Weight: weightTransparency}
	limit := 100.0
	if scanErr != nil {
		sec.Details = fmt.Sprintf("Security scan failed: %v", scanErr)
		trans.Details = "Not evaluated: security scan failed"
		result.Blockers = append(result.Blockers, "security scan failed: "+scanErr.Error())
	} else {
		if check.Incomplete {
			result.Blockers = append(result.Blockers, "security scan incomplete: some content could not be scanned")
		}
		var secFindings, transFindings []Finding
		for _, f := range check.Findings {
			switch {
			case !f.IsSecurity():
				continue
			case isTransparencyCategory(f.Category):
				transFindings = append(transFindings, f)
			default:
				secFindings = append(secFindings, f)
			}
			if f.Severity == SeverityCritical {
				result.Blockers = append(result.Blockers, fmt.Sprintf("%s: %s (%s)", f.RuleID, f.Description, locationOf(f)))
			}
		}
		sec = scoreFindingsCategory("Security", weightSecurity, secFindings,
			"No security issues detected")
		trans = scoreFindingsCategory("Transparency", weightTransparency, transFindings,
			"No exfiltration, obfuscation or prompt-injection patterns detected")
		limit = math.Min(capGrade(&sec, secFindings), capGrade(&trans, transFindings))
		result.Warnings = describeWarnings(append(transFindings, secFindings...))
	}
	result.Categories = append(result.Categories, sec, trans)
	result.Categories = append(result.Categories, scoreQuality(skillPath, check))
	result.Categories = append(result.Categories, scorePublisherCategory(publisher))

	var total, weights float64
	for _, cat := range result.Categories {
		if cat.Skipped {
			continue
		}
		total += cat.Score * cat.Weight
		weights += cat.Weight
	}
	if weights > 0 {
		total /= weights
	}
	if scanErr != nil {
		total = 0
	} else if len(result.Blockers) > 0 {
		total = math.Min(total, criticalCapScore)
	}
	total = math.Min(total, limit)
	result.TotalScore = math.Round(total*10) / 10
	result.Grade = gradeFromScore(result.TotalScore)
	if len(result.Blockers) > 0 {
		result.Grade = GradeF
	}
	result.Summary = generateSummary(result)
	return result, nil
}

// capGrade returns the highest total score that the WARNING findings of a
// category allow, and explains a cap in the category's details.
func capGrade(cat *ScoreCategory, findings []Finding) float64 {
	limit := 100.0
	for _, f := range findings {
		if f.Severity != SeverityWarning {
			continue
		}
		limit = math.Min(limit, warningCapScore)
		if f.Category == CategoryPromptInjection || f.Category == CategoryExfiltration {
			limit = intentCapScore
			break
		}
	}
	if limit < 100 {
		cat.Details += fmt.Sprintf("; grade capped at %s", gradeFromScore(limit))
	}
	return limit
}

func isTransparencyCategory(c string) bool {
	return c == CategoryObfuscation || c == CategoryExfiltration || c == CategoryPromptInjection
}

func locationOf(f Finding) string {
	if f.File == "" {
		return "skill"
	}
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d", f.File, f.Line)
	}
	return f.File
}

// describeWarnings renders the WARNING findings, one entry per rule with its
// first location and the number of others.
func describeWarnings(findings []Finding) []string {
	first, count := []Finding{}, map[string]int{}
	for _, f := range findings {
		if f.Severity != SeverityWarning {
			continue
		}
		if count[f.RuleID]++; count[f.RuleID] == 1 {
			first = append(first, f)
		}
	}
	var out []string
	for _, f := range first {
		where := locationOf(f)
		if n := count[f.RuleID] - 1; n > 0 {
			where += fmt.Sprintf(" and %d more", n)
		}
		out = append(out, fmt.Sprintf("%s: %s (%s)", f.RuleID, f.Description, where))
	}
	return out
}

// scoreFindingsCategory applies the finding-based deductions documented above.
func scoreFindingsCategory(name string, weight float64, findings []Finding, cleanMsg string) ScoreCategory {
	cat := ScoreCategory{Name: name, Weight: weight, Score: 100}

	crit, warnByRule, info := 0, map[string]int{}, 0
	for _, f := range findings {
		switch f.Severity {
		case SeverityCritical:
			crit++
		case SeverityWarning:
			warnByRule[f.RuleID]++
		default:
			info++
		}
	}

	if crit > 0 {
		cat.Score = 0
		cat.Deducts = append(cat.Deducts, Deduction{
			Reason: fmt.Sprintf("%d critical finding(s): installation is blocked", crit),
			Points: 100,
		})
	}
	rules := make([]string, 0, len(warnByRule))
	for id := range warnByRule {
		rules = append(rules, id)
	}
	sort.Strings(rules)
	for _, id := range rules {
		n := warnByRule[id]
		d := warningRuleDeduct + math.Min(float64(n-1)*warningRepeatDeduct, warningRepeatMaxExtra)
		cat.Score -= d
		cat.Deducts = append(cat.Deducts, Deduction{Reason: fmt.Sprintf("warning %s (%d occurrence(s))", id, n), Points: d})
	}
	if info > 0 {
		d := math.Min(float64(info)*infoDeductPer, infoDeductMax)
		cat.Score -= d
		cat.Deducts = append(cat.Deducts, Deduction{Reason: fmt.Sprintf("%d informational finding(s)", info), Points: d})
	}
	cat.Score = math.Max(cat.Score, 0)

	warnTotal := 0
	for _, n := range warnByRule {
		warnTotal += n
	}
	if len(findings) == 0 {
		cat.Details = cleanMsg
	} else {
		cat.Details = fmt.Sprintf("%d issue(s): %d critical, %d warning, %d info", len(findings), crit, warnTotal, info)
	}
	return cat
}

// scoreQuality scores SKILL.md format findings and metadata completeness.
// Format issues are only penalized here (never in Security).
func scoreQuality(skillPath string, check *CheckResult) ScoreCategory {
	cat := ScoreCategory{Name: "Quality", Weight: weightQuality, Score: 100}
	deduct := func(points float64, reason string) {
		cat.Score -= points
		cat.Deducts = append(cat.Deducts, Deduction{Reason: reason, Points: points})
	}

	if check != nil {
		for _, f := range check.Findings {
			if f.IsSecurity() {
				continue
			}
			switch {
			case f.RuleID == "SKILL-FORMAT-MISSING" || f.RuleID == "SKILL-FORMAT-FRONTMATTER":
				deduct(formatBrokenDeduct, f.Description)
			case f.Severity == SeverityWarning:
				deduct(formatErrorDeduct, f.Description)
			default:
				deduct(formatAdvisoryDeduct, f.Description)
			}
		}
	}

	if FindSkillMD(skillPath) {
		if meta, err := ParseSkillMD(skillPath); err == nil && meta != nil {
			if meta.Description != "" && len([]rune(meta.Description)) < minDescriptionLen {
				deduct(shortDescDeduct, fmt.Sprintf("Description is shorter than %d characters; agents use it to decide when to load the skill", minDescriptionLen))
			}
			if meta.Version == "" {
				deduct(noVersionDeduct, "No version in SKILL.md frontmatter")
			}
		}
		if n := skillBodyLength(skillPath); n >= 0 && n < minBodyLen {
			deduct(emptyBodyDeduct, "SKILL.md contains little or no instructions after the frontmatter")
		}
	}

	cat.Score = math.Max(cat.Score, 0)
	if len(cat.Deducts) == 0 {
		cat.Details = "Valid SKILL.md with complete metadata and instructions"
	} else {
		cat.Details = fmt.Sprintf("%d quality issue(s) found", len(cat.Deducts))
	}
	return cat
}

// skillBodyLength returns the number of non-space characters after the
// frontmatter of SKILL.md, or -1 if it cannot be read.
func skillBodyLength(skillPath string) int {
	data, err := readFileIfSafe(filepath.Join(skillPath, "SKILL.md"), maxSkillFileSize)
	if err != nil {
		return -1
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if strings.HasPrefix(strings.TrimLeft(text, "\n"), "---") {
		text = strings.TrimLeft(text, "\n")
		if i := strings.Index(text[3:], "\n---"); i >= 0 {
			text = text[3+i+4:]
		}
	}
	n := 0
	for _, r := range text {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// scorePublisherCategory evaluates the trustworthiness of the skill publisher.
// Without publisher information the category is skipped (neutral).
func scorePublisherCategory(publisher *PublisherInfo) ScoreCategory {
	cat := ScoreCategory{
		Name:   "Publisher",
		Weight: weightPublisher,
		Score:  publisherBaseScore, // Start at base, earn points for trust signals
	}

	if publisher == nil {
		cat.Skipped = true
		cat.Details = "Not evaluated: no publisher information (local source, non-GitHub host, or GitHub API unavailable); excluded from the total"
		return cat
	}

	// Organization accounts are more trustworthy
	if publisher.IsOrg {
		cat.Score += orgBonus
		cat.Details = fmt.Sprintf("Organization: %s", publisher.Owner)
	}

	// Stars indicate community trust
	starBonus := math.Min(float64(publisher.RepoStars)/starBonusDivisor, starBonusMax)
	cat.Score += starBonus

	// Account age (1 point per year, capped)
	ageBonus := math.Min(float64(publisher.AccountAge), accountAgeBonusMax)
	cat.Score += ageBonus

	// License present (bonus for having one, no bonus without)
	if publisher.HasLicense {
		cat.Score += licensePresentBonus
	} else {
		cat.Deducts = append(cat.Deducts, Deduction{
			Reason: "No license detected in repository (missing bonus)",
			Points: 0, // Not a deduction; license is a bonus, not a baseline
		})
	}

	cat.Score = math.Min(cat.Score, 100)

	if cat.Details == "" {
		cat.Details = fmt.Sprintf("Publisher: %s (stars: %d, age: %d years)",
			publisher.Owner, publisher.RepoStars, publisher.AccountAge)
	}

	return cat
}

// gradeRank returns numerical rank for comparison (lower is better)
func gradeRank(g ScoreGrade) int {
	switch g {
	case GradeA:
		return 1
	case GradeB:
		return 2
	case GradeC:
		return 3
	case GradeD:
		return 4
	default:
		return 5
	}
}

// GradeBelowThreshold returns true if grade is worse than the threshold.
// An unrecognized threshold is treated as GradeD (the default gate), so a
// typo cannot silently disable the check.
func GradeBelowThreshold(grade, threshold ScoreGrade) bool {
	switch threshold {
	case GradeA, GradeB, GradeC, GradeD, GradeF:
	default:
		threshold = GradeD
	}
	return gradeRank(grade) > gradeRank(threshold)
}

func gradeFromScore(score float64) ScoreGrade {
	switch {
	case score >= thresholdA:
		return GradeA
	case score >= thresholdB:
		return GradeB
	case score >= thresholdC:
		return GradeC
	case score >= thresholdD:
		return GradeD
	default:
		return GradeF
	}
}

func generateSummary(result *ScoreResult) string {
	if len(result.Blockers) > 0 {
		return fmt.Sprintf("Failed trust assessment: %d blocking issue(s) — %s. Not recommended for installation.",
			len(result.Blockers), result.Blockers[0])
	}
	switch result.Grade {
	case GradeA:
		return "Excellent trust score. No significant issues detected."
	case GradeB:
		return "Good trust score. Minor issues detected but generally safe to use."
	case GradeC:
		return "Acceptable trust score. Some concerns found — review details before installing."
	case GradeD:
		return "Poor trust score. Significant issues detected — use with caution."
	default:
		return "Failed trust assessment. Multiple security or transparency issues found — not recommended."
	}
}
