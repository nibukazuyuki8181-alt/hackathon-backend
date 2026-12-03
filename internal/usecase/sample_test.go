package usecase

import (
	"encoding/json"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 見本のデータは、写真がそろい、状態・進め方・配送が決まった値になっていること。
func TestSampleData(t *testing.T) {
	var d sampleData
	if err := json.Unmarshal(sampleUserJSON, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Items) == 0 || len(d.Intents) == 0 {
		t.Fatal("empty sample")
	}
	for _, it := range d.Items {
		if SamplePhotos[it.Photo] == "" {
			t.Errorf("%s: no photo %q", it.Name, it.Photo)
		}
		if !domain.Condition(it.Condition).Valid() || !domain.NegotiationStyle(it.Style).Valid() || !domain.ShippingMethod(it.ShippingMethod).Valid() {
			t.Errorf("%s: bad enum", it.Name)
		}
	}
	for _, in := range d.Intents {
		if !domain.ValidIntentText(in.Text) || in.MaxPrice < 300 {
			t.Errorf("bad intent %q", in.Text)
		}
	}
}
