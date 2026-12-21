package biz

import "testing"

func TestAiMemoryKeywordTermsExtractsChineseBigrams(t *testing.T) {
	terms := aiMemoryKeywordTerms("请用简洁的方式回复这次问题")
	for _, want := range []string{"简洁", "回复"} {
		found := false
		for _, term := range terms {
			if term == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("关键词 %q 未提取，结果=%v", want, terms)
		}
	}
}
