package modelrouter

import (
	"strings"
	"unicode/utf8"
)

// sourceBaseTier maps novel-domain feature entries to a base difficulty.
// Sources not listed default to Light (safe cheap default).
// V0 §六 first priority: NovelDock feature entry.
func sourceBaseTier(src TaskSource) (Difficulty, string, bool) {
	switch src {
	case SourceChat, SourceTitleGen, SourceSummary, SourceExtract, SourceSideChat, SourceSessionTitle:
		return Light, string(src), true
	case SourceSettingTidy:
		// V0: simple setting tidy is light or medium; elevate via text intent.
		return Light, string(src), true
	case SourceChapterAnalyze, SourceCharacterAnalyze, SourceWorldviewAnalyze, SourcePlotSuggest, SourceCompact:
		return Medium, string(src), true
	case SourceOutline, SourceVolumePlan, SourceChapterGen, SourceChapterContinue, SourceChapterRewrite,
		SourceMultiChapterAnalyz, SourceFullNovel:
		return Heavy, string(src), true
	case SourceHealthCheck, SourceManualModel:
		return Light, string(src), true
	case "":
		return Light, "default_chat", false
	default:
		return Light, "unknown_source:" + string(src), false
	}
}

func maxDiff(a, b Difficulty) Difficulty {
	rank := map[Difficulty]int{Light: 1, Medium: 2, Heavy: 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// Classify applies: feature entry → request features → elevate-only rules.
// It never calls a model.
func Classify(in ClassifyInput) ClassifyResult {
	src := in.Source
	if src == "" {
		src = SourceChat
	}
	out := ClassifyResult{
		Source:    src,
		FileCount: in.FileCount,
		ToolsHint: in.ToolsHint,
		LongCtx:   in.ContextTokens >= 8000 || utf8.RuneCountInString(in.Text) >= 4000,
		LongOut:   in.ExpectLongOutput,
	}
	if in.ManualModel {
		out.Difficulty = Light
		out.BaseTier = Light
		out.Reasons = []string{"manual_model"}
		return out
	}
	if src == SourceHealthCheck {
		out.Difficulty = Light
		out.BaseTier = Light
		out.Reasons = []string{"health_check"}
		return out
	}

	base, reason, known := sourceBaseTier(src)
	out.BaseTier = base
	if known {
		out.Reasons = append(out.Reasons, "entry:"+reason)
	} else if src == SourceChat || src == "" {
		out.Reasons = append(out.Reasons, "entry:chat")
	} else {
		out.Reasons = append(out.Reasons, reason)
	}

	feat := featureTier(in, &out)
	final := maxDiff(base, feat)
	if final != base {
		out.Elevated = true
		out.Reasons = append(out.Reasons, "elevated:"+string(final))
	}
	// Explicit heavy entry is never lowered by short text (V0 elevate-only).
	if base == Heavy {
		final = Heavy
	}
	if final == "" {
		final = Light
		out.Reasons = append(out.Reasons, "default:light")
	}
	out.Difficulty = final
	return out
}

func textHasAny(text string, parts ...string) bool {
	for _, p := range parts {
		if p != "" && strings.Contains(text, p) {
			return true
		}
	}
	return false
}

func firstContaining(text string, parts []string) string {
	for _, p := range parts {
		if p != "" && strings.Contains(text, p) {
			return p
		}
	}
	return ""
}

// matchMediumIntent detects analysis / suggestion intents (V0 medium).
// Checked before heavy gen so "剧情建议下一章怎么写" stays medium.
func matchMediumIntent(text string) (bool, string) {
	advice := []string{
		"剧情建议", "情节建议", "建议下一章", "怎么写", "如何写",
		"分析章节", "章节分析", "角色分析", "设定整理", "整理设定",
		"analyze chapter", "character analysis", "worldbuilding", "plot suggest",
		"人物动机", "单章节",
	}
	if hit := firstContaining(text, advice); hit != "" {
		return true, "intent:medium:advise:" + hit
	}
	analyzeVerbs := []string{"分析", "归纳", "建议"}
	analyzeObjs := []string{"章", "章节", "角色", "设定", "剧情", "世界观", "节奏", "人物"}
	if textHasAny(text, analyzeVerbs...) && textHasAny(text, analyzeObjs...) {
		return true, "intent:medium:analyze"
	}
	if strings.Contains(text, "分析一下") || strings.Contains(text, "分析这") {
		return true, "intent:medium:analyze"
	}
	if strings.Contains(text, "节奏") {
		return true, "intent:medium:pacing"
	}
	if strings.Contains(text, "世界观") {
		return true, "intent:medium:worldview"
	}
	return false, ""
}

// matchHeavyIntent detects creation / planning intents (V0 heavy).
func matchHeavyIntent(text string) (bool, string) {
	// Standalone planning / multi-chapter keywords.
	planKW := []string{
		"大纲", "分卷", "整本", "多章节", "综合规划", "剧情规划", "后续剧情",
		"plot arc", "full novel", "outline",
	}
	if hit := firstContaining(text, planKW); hit != "" {
		return true, "intent:heavy:plan:" + hit
	}

	// Explicit chapter-gen phrases (no bare "写" — avoids "怎么写" false positives).
	genPhrases := []string{
		"生成章节", "章节生成", "生成下一章", "生成一章", "写下一章", "写一章", "写章节",
		"写下章", "写这章", "写本章", "续写", "重写章节", "章节重写", "开写下章", "开写下一章",
		"继续写这一章", "继续写下一章", "接着写", "write a chapter", "generate chapter",
		"rewrite chapter", "continue the chapter", "next chapter", "write the next",
	}
	if hit := firstContaining(text, genPhrases); hit != "" {
		return true, "intent:heavy:gen_chapter:" + hit
	}

	// Combo: create verb + chapter noun.
	createVerbs := []string{
		"生成", "续写", "重写", "开写", "接着写", "继续写", "写下",
	}
	chapterNouns := []string{"章节", "下一章", "一章", "下章", "本章", "这一章", "章"}
	if textHasAny(text, createVerbs...) && textHasAny(text, chapterNouns...) {
		return true, "intent:heavy:gen_chapter"
	}

	// English: write|generate|continue|rewrite near "chapter".
	if strings.Contains(text, "chapter") && textHasAny(text, "write", "generate", "continue", "rewrite") {
		return true, "intent:heavy:gen_chapter:en"
	}
	return false, ""
}

func matchLightIntent(text string) (bool, string) {
	lightKW := []string{
		"标题", "摘要", "提取", "格式整理", "格式", "title", "summarize", "summary", "extract",
	}
	if hit := firstContaining(text, lightKW); hit != "" {
		return true, "intent:light:" + hit
	}
	return false, ""
}

// featureTier implements V0 §六 second priority (request features) + text intents.
func featureTier(in ClassifyInput, out *ClassifyResult) Difficulty {
	text := strings.ToLower(strings.TrimSpace(in.Text))
	runes := utf8.RuneCountInString(text)
	tier := Light

	// Intent order: medium advice first, then heavy creation (may elevate further).
	if ok, reason := matchMediumIntent(text); ok {
		tier = maxDiff(tier, Medium)
		out.Reasons = append(out.Reasons, reason)
	}
	if ok, reason := matchHeavyIntent(text); ok {
		tier = maxDiff(tier, Heavy)
		out.Reasons = append(out.Reasons, reason)
	}
	if tier == Light {
		if ok, reason := matchLightIntent(text); ok {
			out.Reasons = append(out.Reasons, reason)
		}
	}

	// Request metadata (V0 §六).
	switch {
	case in.FileCount >= 3 || in.MultiStepHint:
		tier = maxDiff(tier, Heavy)
		out.Reasons = append(out.Reasons, "multi_file_or_steps")
	case in.FileCount >= 1:
		tier = maxDiff(tier, Medium)
		out.Reasons = append(out.Reasons, "has_files")
	}

	if out.LongCtx {
		tier = maxDiff(tier, Heavy)
		out.Reasons = append(out.Reasons, "long_context")
	} else if in.ContextTokens >= 3000 || runes >= 1500 {
		tier = maxDiff(tier, Medium)
		out.Reasons = append(out.Reasons, "medium_context")
	}

	if in.ExpectLongOutput {
		tier = maxDiff(tier, Heavy)
		out.Reasons = append(out.Reasons, "long_output")
	}
	if in.ToolsHint && !in.MultiStepHint {
		tier = maxDiff(tier, Medium)
		out.Reasons = append(out.Reasons, "tools")
	}

	// short_prompt is annotation only when still light — not a cause of light.
	if tier == Light && runes > 0 && runes < 40 && in.FileCount == 0 && !in.ToolsHint && !in.ExpectLongOutput {
		out.Reasons = append(out.Reasons, "short_prompt")
	}
	return tier
}
