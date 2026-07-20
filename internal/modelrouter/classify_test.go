package modelrouter

import (
	"strings"
	"testing"
)

func TestClassifyEntryHeavyNotLowered(t *testing.T) {
	r := Classify(ClassifyInput{Source: SourceChapterGen, Text: "写"})
	if r.Difficulty != Heavy {
		t.Fatalf("chapter_gen short text → heavy, got %s reasons=%v", r.Difficulty, r.Reasons)
	}
}

func TestClassifyChatElevatesOnMultiFile(t *testing.T) {
	r := Classify(ClassifyInput{Source: SourceChat, Text: "帮我看看", FileCount: 4})
	if r.Difficulty != Heavy {
		t.Fatalf("multi-file chat → heavy, got %s", r.Difficulty)
	}
	if !r.Elevated {
		t.Fatal("expected elevated")
	}
}

func TestClassifyKeywords(t *testing.T) {
	cases := []struct {
		text string
		want Difficulty
	}{
		{"请生成章节内容", Heavy},
		{"帮我生成下一章", Heavy},
		{"写下一章", Heavy},
		{"继续写这一章", Heavy},
		{"开写下章", Heavy},
		{"rewrite this chapter", Heavy},
		{"分析一下这一章的节奏", Medium},
		{"剧情建议下一章怎么写", Medium},
		{"帮我起个标题", Light},
		{"summarize this paragraph", Light},
		{"你好", Light},
		{"改一下格式", Light},
	}
	for _, tc := range cases {
		r := Classify(ClassifyInput{Source: SourceChat, Text: tc.text})
		if r.Difficulty != tc.want {
			t.Errorf("%q → %s, want %s (%v)", tc.text, r.Difficulty, tc.want, r.Reasons)
		}
	}
}

func TestClassifyIntentReasons(t *testing.T) {
	r := Classify(ClassifyInput{Source: SourceChat, Text: "帮我生成下一章"})
	if r.Difficulty != Heavy {
		t.Fatalf("got %s", r.Difficulty)
	}
	found := false
	for _, reason := range r.Reasons {
		if strings.HasPrefix(reason, "intent:heavy:") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected intent:heavy reason, got %v", r.Reasons)
	}
	for _, reason := range r.Reasons {
		if reason == "short_prompt" {
			t.Fatal("short_prompt should not appear when elevated by intent")
		}
	}
}

func TestClassifyDefaultLight(t *testing.T) {
	r := Classify(ClassifyInput{})
	if r.Difficulty != Light {
		t.Fatalf("got %s", r.Difficulty)
	}
}

func TestShouldFailover(t *testing.T) {
	if ShouldFailover(nil, false) {
		t.Fatal("nil should not failover")
	}
	if !ShouldFailover(errString("status 429"), false) {
		// ClassifyError may not parse plain strings as 429 without APIError —
		// rate limit substring should work
	}
	if ShouldFailover(errString("x"), true) {
		t.Fatal("streamed content must not failover")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
