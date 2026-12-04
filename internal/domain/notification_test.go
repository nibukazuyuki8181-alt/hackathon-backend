package domain

import (
	"strings"
	"testing"
	"time"
)

func TestMailForLang(t *testing.T) {
	ja := MailFor(NotifyShipped, "https://app.example/orders/1", LangJa)
	if !strings.HasPrefix(ja.Subject, "【wanted】商品が発送されました") {
		t.Errorf("ja subject = %q", ja.Subject)
	}
	en := MailFor(NotifyShipped, "https://app.example/orders/1", LangEn)
	if en.Subject != "[wanted] Your item has been shipped" || !strings.Contains(en.Body, "https://app.example/orders/1") {
		t.Errorf("en mail = %+v", en)
	}
	// 言語が空（古い会員）は日本語
	if MailFor(NotifyShipped, "u", "").Subject != ja.Subject {
		t.Error("empty lang should be Japanese")
	}
}

func TestParseLang(t *testing.T) {
	if _, ok := ParseLang("fr"); ok {
		t.Error("fr should be rejected")
	}
	if l, ok := ParseLang("en"); !ok || l != LangEn {
		t.Error("en should be accepted")
	}
}

func TestShouldMailMessageAgain(t *testing.T) {
	now := time.Now()
	old, recent := now.Add(-MessageMailInterval), now.Add(-time.Minute)
	if ShouldMailMessageAgain(nil, now) {
		t.Error("a mail that is still queued must not be queued again")
	}
	if ShouldMailMessageAgain(&recent, now) {
		t.Error("a mail sent just now must not be sent again")
	}
	if !ShouldMailMessageAgain(&old, now) {
		t.Error("after the interval, mail again")
	}
}
