package captcha

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestTextKinds(t *testing.T) {
	for _, k := range []Kind{KindDigit, KindAlpha, KindAlnum, KindChinese, KindMath} {
		e := New(Options{Kind: k, Length: 5}, NewMemoryStore(10))
		ch, err := e.Generate(context.Background())
		if err != nil {
			t.Fatalf("%s: generate: %v", k, err)
		}
		if !strings.HasPrefix(ch.Image, "data:image/") {
			t.Fatalf("%s: image not data uri", k)
		}
		// 拿存储里的答案验证正确答案能过、错误答案不能过、且一次性
		ms := e.store.(*memoryStore)
		var stored string
		for _, v := range ms.items {
			stored = v.answer
		}
		_, ans, _ := strings.Cut(stored, "|")
		if k != KindMath && k != KindChinese {
			ans = strings.ToUpper(ans) // 默认大小写不敏感
		}
		if !e.Verify(context.Background(), ch.ID, ans) {
			t.Fatalf("%s: correct answer rejected (stored=%q)", k, stored)
		}
		if e.Verify(context.Background(), ch.ID, ans) {
			t.Fatalf("%s: answer reusable", k)
		}
	}
}

func TestClickVerify(t *testing.T) {
	if !verifyClick("10,10;100,50", "12,8;98,52") {
		t.Fatal("near hits should pass")
	}
	if verifyClick("10,10;100,50", "12,8") {
		t.Fatal("missing click should fail")
	}
	if verifyClick("10,10;100,50", "12,8;12,9") {
		t.Fatal("same target twice should fail")
	}
	if verifyClick("10,10;100,50", "12,8;98,52;50,50") {
		t.Fatal("extra click should fail")
	}
	if verifyClick("10,10", "40,10") {
		t.Fatal("far click should fail")
	}
}

func TestClickChallenge(t *testing.T) {
	e := New(Options{Kind: KindClick, Width: 320, Height: 160}, NewMemoryStore(10))
	ch, err := e.Generate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ch.Kind != "click" || ch.Thumb == "" || !strings.Contains(ch.Prompt, "点击") {
		t.Fatalf("bad challenge: %+v", ch)
	}
	ms := e.store.(*memoryStore)
	var stored string
	for _, v := range ms.items {
		stored = v.answer
	}
	_, ans, _ := strings.Cut(stored, "|")
	if !e.Verify(context.Background(), ch.ID, ans) {
		t.Fatal("exact centers should pass")
	}
}

func TestMemoryStoreExpiry(t *testing.T) {
	s := NewMemoryStore(10)
	_ = s.Set(context.Background(), "a", "x", 10*time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	if _, ok := s.Take(context.Background(), "a"); ok {
		t.Fatal("expired item returned")
	}
}

func TestLegacyAPI(t *testing.T) {
	r, err := Generate()
	if err != nil || r.ID == "" || r.Image == "" {
		t.Fatalf("legacy generate: %v %+v", err, r)
	}
	if Verify(r.ID, "definitely-wrong") {
		t.Fatal("wrong answer passed")
	}
}
