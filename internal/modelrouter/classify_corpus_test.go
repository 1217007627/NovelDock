package modelrouter

import "testing"

func TestClassifyCorpusLightMediumHeavy(t *testing.T) {
	light := []ClassifyInput{
		{Source: SourceChat, Text: "你好"},
		{Source: SourceTitleGen, Text: "起个书名"},
		{Source: SourceSummary, Text: "总结这段"},
		{Source: SourceExtract, Text: "提取关键信息"},
		{Source: SourceSideChat, Text: "这是什么意思"},
		{Source: SourceSessionTitle, Text: "rename"},
		{Source: SourceChat, Text: "帮我改一下格式"},
		{Source: SourceChat, Text: "title for this scene"},
		{Source: SourceChat, Text: "summarize in one sentence"},
		{Source: SourceSettingTidy, Text: "整理一下人物小传条目名"},
	}
	medium := []ClassifyInput{
		{Source: SourceChapterAnalyze, Text: "看看"},
		{Source: SourceCharacterAnalyze, Text: "x"},
		{Source: SourceWorldviewAnalyze, Text: "x"},
		{Source: SourcePlotSuggest, Text: "x"},
		{Source: SourceCompact, Text: "compress"},
		{Source: SourceChat, Text: "分析一下这一章的节奏", FileCount: 1},
		{Source: SourceChat, Text: "角色分析：女主动机", FileCount: 1},
		{Source: SourceChat, Text: "剧情建议下一章怎么写"},
		{Source: SourceSettingTidy, Text: "整理设定并归纳冲突", FileCount: 2},
		{Source: SourceChat, Text: "character analysis of the villain", FileCount: 1},
	}
	heavy := []ClassifyInput{
		{Source: SourceChapterGen, Text: "写"},
		{Source: SourceChapterContinue, Text: "续"},
		{Source: SourceChapterRewrite, Text: "重写"},
		{Source: SourceOutline, Text: "大纲"},
		{Source: SourceVolumePlan, Text: "分卷"},
		{Source: SourceFullNovel, Text: "整本"},
		{Source: SourceMultiChapterAnalyz, Text: "多章节"},
		{Source: SourceChat, Text: "请生成章节内容", FileCount: 0},
		{Source: SourceChat, Text: "帮我生成下一章", FileCount: 0},
		{Source: SourceChat, Text: "继续写这一章", FileCount: 0},
		{Source: SourceChat, Text: "开写下章", FileCount: 0},
		{Source: SourceChat, Text: "rewrite this chapter", FileCount: 0},
		{Source: SourceChat, Text: "综合规划后续剧情", FileCount: 5},
		{Source: SourceChat, Text: "write a chapter about the duel", ExpectLongOutput: true},
	}
	for i, in := range light {
		if got := Classify(in).Difficulty; got != Light {
			t.Fatalf("light[%d] got %s reasons=%v", i, got, Classify(in).Reasons)
		}
	}
	for i, in := range medium {
		got := Classify(in).Difficulty
		if got == Light {
			t.Fatalf("medium[%d] unexpectedly light reasons=%v", i, Classify(in).Reasons)
		}
		// Advice-style chat must stay medium (not jump to heavy via "下一章").
		if in.Text == "剧情建议下一章怎么写" && got != Medium {
			t.Fatalf("plot suggest chat → medium, got %s reasons=%v", got, Classify(in).Reasons)
		}
		if got != Medium && got != Heavy {
			t.Fatalf("medium[%d] got %s (want medium+)", i, got)
		}
	}
	for i, in := range heavy {
		if got := Classify(in).Difficulty; got != Heavy {
			t.Fatalf("heavy[%d] got %s reasons=%v", i, got, Classify(in).Reasons)
		}
	}
}
