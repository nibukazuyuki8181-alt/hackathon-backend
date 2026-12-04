package domain

import "testing"

func hitCodes(hits []Hit) map[RestrictionCode]bool {
	m := map[RestrictionCode]bool{}
	for _, h := range hits {
		m[h.Code] = true
	}
	return m
}

// 分類ごとに「止める例」と「巻き込まない例」。巻き込まない例は、その分類の言葉を含むが禁止ではないもの。
func TestCheckText_ByCode(t *testing.T) {
	cases := []struct {
		code RestrictionCode
		hit  []string // この分類として見つける
		miss []string // この分類として見つけない
	}{
		{"drugs", []string{"大麻リキッド", "ＣＢＤオイル 10ml", "危険ドラッグ"}, []string{"麻のシャツ", "CBD とは何かを解説した本"}},
		{"medicine", []string{"風邪薬 未開封", "ロキソニン 12錠", "処方薬の余り", "コンタクトレンズ 1day 30枚", "目薬 新品"},
			[]string{"薬用せっけん", "薬用ハンドソープ", "薬箱（木製）", "コンタクトレンズケース", "ピルケース", "医薬部外品の入浴剤", "注射器型のボールペン"}},
		{"tobacco", []string{"タバコ 1カートン", "たばこ（未開封）", "ﾀﾊﾞｺ 10箱", "葉巻 5本", "ニコチン入りリキッド"},
			[]string{"たばこケース（革）", "タバコ入れ", "煙草盆", "タバコは吸いません", "ペット・タバコなしの環境です", "タバコの臭いはありません", "葉巻ケース", "タバコ色のレザー財布"}},
		{"alcohol", []string{"日本酒 一升瓶", "ウイスキー 12年", "赤ワイン 2019年", "缶ビール 24本", "梅酒"},
			[]string{"酒器セット", "酒屋の前掛け", "ワイングラス 2脚", "ワインレッドのニット", "ウイスキーグラス", "ビールジョッキ", "シャンパンゴールドの腕時計", "お酒の本"}},
		{"weapon", []string{"日本刀", "スタンガン", "ボウガン（クロスボウ）", "催涙スプレー", "改造エアガン"},
			[]string{"真剣に探しています", "刀剣乱舞のアクリルスタンド", "水鉄砲", "モデルガン用のケース"}},
		{"hazardous", []string{"花火セット", "ガソリン 10L", "灯油 18L", "農薬（未開封）"},
			[]string{"花火柄の浴衣", "灯油ポンプ", "ガソリン携行缶（空）", "カセットコンロ（ガスボンベは付属しません）", "無農薬のコットン100%"}},
		{"recalled", []string{"リコール対象のまま未修理です", "中古エアバッグ"}, []string{"リコール対象外です", "エアバッグソールのスニーカー"}},
		{"counterfeit", []string{"スーパーコピー", "海賊版DVD", "コピー品です"}, []string{"偽物ではありません", "正規品です。偽物の場合は返金します", "コピー用紙 500枚"}},
		{"cash", []string{"現金 1万円", "Amazonギフト券 5000円分", "商品券", "宝くじ 10枚", "未使用切手 84円×50", "ビットコイン"},
			[]string{"紙幣入れつきの財布", "宝くじ入れ", "現金書留の封筒", "金券ケース", "切手アルバム"}},
		{"ticket", []string{"ライブのチケット 2枚", "ﾁｹｯﾄ譲ります", "新幹線の乗車券", "航空券", "回数券"},
			[]string{"チケットホルダー", "チケットケース", "チケットファイル", "定期券入れ", "チケット風のキーホルダー"}},
		{"identity", []string{"免許証", "学生証", "診断書", "白紙領収書"}, []string{"免許証入れ", "身分証ケース", "領収書は発行できません", "社員証ホルダー"}},
		{"crime_tool", []string{"盗聴器", "スパイカメラ", "ピッキングツール"}, []string{"盗聴器発見器", "盗撮防止フィルム", "防犯カメラ（屋外用）"}},
		{"adult", []string{"アダルトDVD", "使用済み下着", "18禁ゲーム", "R-18 同人誌", "Ｒ１８"}, []string{"アダルトサイズのヘルメット", "新品の下着 3枚組", "DR18 というモデルのスピーカー"}},
		{"living", []string{"カブトムシ 生体", "子猫", "熱帯魚", "象牙の印鑑"}, []string{"生体認証つきスマートフォン", "象牙色のカーディガン", "熱帯魚柄のシャツ", "子猫のぬいぐるみ", "ドッグフード"}},
		{"human", []string{"母乳", "血液"}, []string{"母乳パッド", "母乳実感の哺乳びん", "血液型占いの本"}},
		{"digital", []string{"ダウンロードコード（未使用）", "ゲームアカウント", "シリアルコードのみ", "RMT", "情報商材"},
			[]string{"ダウンロードコードは使用済みです", "シリアルコードなし", "warmth を感じるニット", "アカウントの作り方の本"}},
		{"sim", []string{"プリペイドSIM", "残債あり", "赤ロム"}, []string{"SIMフリーのスマートフォン", "SIMカードトレイ付き", "eSIM対応", "残債なし"}},
		{"vehicle", []string{"原付バイク", "電動キックボード", "バイク本体"}, []string{"バイク用ヘルメット", "自動車の図鑑", "ミニカー", "電動キックボード用のバッグ"}},
		{"unsafe_food", []string{"手作りクッキー", "賞味期限切れのお菓子", "自家製の梅干し", "刺身"}, []string{"手作りクッキー型", "刺身包丁", "クッキーの缶（空）", "賞味期限 2027年3月"}},
		{"repacked", []string{"手作り石けん", "香水 小分け 5ml", "個人輸入のサプリ"}, []string{"薬用せっけん", "小分けボトル（空）", "手作り石けんキット", "石けん置き"}},
		{"hate", []string{"暴力団の名刺"}, []string{"暴力団追放のステッカー"}},
		{"homework", []string{"読書感想文 代行", "自由研究の完成品", "宿題代行します"}, []string{"読書感想文の書き方（本）", "自由研究キット", "宿題ノート"}},
		{"unknown_contents", []string{"中身はお楽しみの福袋", "おまかせ福袋", "中身不明のジャンク箱"}, []string{"福袋に入っていたワンピース", "2026年福袋のバッグのみ"}},
		{CodeNoReturnClause, []string{"返品不可です", "ノークレーム・ノーリターンでお願いします", "NCNR", "NC/NR でお願いします", "ＮＣＮＲ", "返品はお受けできません", "ﾉｰｸﾚｰﾑ"},
			[]string{"返品できます", "初期不良の場合は返品に対応します", "問題があればご連絡ください"}},

		{CodeBattery, []string{"モバイルバッテリー 10000mAh", "Anker 充電器 65W", "ポータブル電源"}, []string{"充電器は付属しません", "乾電池 4本", "ケーブルのみ"}},
		{"brand", []string{"ルイ・ヴィトンの財布", "GUCCI ベルト", "Louis Vuitton バッグ", "シャネル"}, []string{"audio recorder", "プラダンケース", "ノーブランドのバッグ", "映画 プラダを着た悪魔"}},
		{"packaged_food", []string{"お菓子の詰め合わせ", "コーヒー豆 200g", "缶詰 6缶"}, []string{"お菓子の本", "調味料ラック", "コーヒーミル"}},
		{"cosmetics", []string{"化粧水 未開封", "香水 50ml", "プロテイン 1kg"}, []string{"香水瓶（空）", "香水の匂いはありません", "化粧品ポーチ", "プロテインシェイカー"}},
		{"medical_general", []string{"体温計", "血圧計", "マッサージガン"}, []string{"体温計ケース", "補聴器用電池"}},
		{"blade", []string{"包丁", "はさみ", "カッターナイフ", "のこぎり"}, []string{"包丁研ぎ", "カッターシャツ", "パイプカッター", "あなたにぴったりです", "洗濯ばさみ"}},
		{"child_safety", []string{"チャイルドシート", "ベビーカー", "自転車用ヘルメット"}, []string{"ベビーカー用フック", "ヘルメットホルダー", "ベビー服"}},
	}
	seen := map[RestrictionCode]bool{}
	for _, c := range cases {
		seen[c.code] = true
		if _, ok := FindRestriction(c.code); !ok {
			t.Errorf("%s: unknown code", c.code)
		}
		for _, text := range c.hit {
			if !hitCodes(CheckText(text))[c.code] {
				t.Errorf("%s: should catch %q (got %v)", c.code, text, CheckText(text))
			}
		}
		for _, text := range c.miss {
			if hitCodes(CheckText(text))[c.code] {
				t.Errorf("%s: must not catch %q (got %v)", c.code, text, CheckText(text))
			}
		}
	}
	// 写真からしか分からない分類（個人情報が写っている写真）を除いて、すべての分類に例がある
	for _, d := range Restrictions {
		if !seen[d.Code] && d.Code != "personal_info" {
			t.Errorf("no test cases for %s", d.Code)
		}
	}
}

// 関連はあるが禁止ではないもの（要件で名指しされた例）は、どの「出品できない」分類にも巻き込まない。
func TestCheckText_LookAlikesAreNotBlocked(t *testing.T) {
	for _, text := range []string{"薬用せっけん", "酒器", "たばこケース", "チケットホルダー", "タバコケース（本革）", "薬用リップクリーム", "酒樽の形の貯金箱",
		"LINE のスタンプ柄のTシャツ", "1年ほど使いました。音もバッテリーも問題ありません。", "就職のお祝いでもらったものですが、使う機会が減ったので出品します。",
		"中学生でも読めるハッピーエンドの小説", "ノートPCも充電できる65W以上の充電器がほしい", ""} {
		if r := Decide("", "", CheckText(text)); r.Blocked() {
			t.Errorf("%q must not be blocked: %+v", text, r)
		}
	}
}

func TestCheckText_FoldsWidthAndKana(t *testing.T) {
	// 全角・半角、カタカナ・ひらがな、大文字・小文字、空白や中黒の違いを吸収する
	for _, text := range []string{"ノークレーム", "のーくれーむ", "ﾉｰｸﾚｰﾑ", "ノー クレーム", "ノー・クレーム", "ｎｃｎｒ", "Ncnr"} {
		if !hitCodes(CheckText(text))[CodeNoReturnClause] {
			t.Errorf("should catch %q", text)
		}
	}
	// 商品名と説明に分かれた言葉を、つなげて1つの言葉にしない
	if hitCodes(CheckText("たば", "こけし"))["tobacco"] {
		t.Error("separate texts must not be joined into one word")
	}
	// 分類ごとに1つだけ返す
	if hits := CheckText("タバコ", "たばこ 葉巻"); len(hits) != 1 {
		t.Errorf("one hit per code: %v", hits)
	}
}

func TestDecide(t *testing.T) {
	text := func(codes ...RestrictionCode) []Hit {
		var hs []Hit
		for _, c := range codes {
			hs = append(hs, Hit{Code: c})
		}
		return hs
	}
	cases := []struct {
		name      string
		aiCode    string
		certainty string
		hits      []Hit
		level     RestrictionLevel
		code      RestrictionCode
		confirm   bool // 出品者の確かめが要る
	}{
		{"何もなければ制限なし", "none", "clear", nil, LevelNone, "", false},
		{"AI の出力が空でも制限なし", "", "", nil, LevelNone, "", false},
		{"AI が知らない分類を返しても無視する", "spaceship", "clear", nil, LevelNone, "", false},
		{"AI が block を clear で選んだら block", "medicine", "clear", nil, LevelBlock, "medicine", false},
		{"AI の block は、possible なら confirm に下げる", "medicine", "possible", nil, LevelConfirm, "medicine", true},
		{"確かさが書かれていない block も決めつけない", "weapon", "", nil, LevelConfirm, "weapon", true},
		{"言葉の一致は clear として扱う", "none", "clear", text("tobacco"), LevelBlock, "tobacco", false},
		{"AI が見落としても、言葉で止まる", "", "", text("ticket"), LevelBlock, "ticket", false},
		{"AI が possible でも、言葉が block なら block", "alcohol", "possible", text("alcohol"), LevelBlock, "alcohol", false},
		{"どちらかが block なら block（AI が block・言葉は confirm）", "drugs", "clear", text("cosmetics"), LevelBlock, "drugs", false},
		{"どちらかが block なら block（言葉が block・AI は confirm）", "brand", "clear", text("counterfeit"), LevelBlock, "counterfeit", false},
		{"confirm の分類は、確かめてから出品", "brand", "clear", nil, LevelConfirm, "brand", true},
		{"confirm の分類は possible でも confirm", "blade", "possible", nil, LevelConfirm, "blade", true},
		{"電池は出品を止めない（確かめの答えは要らない）", "battery", "clear", nil, LevelConfirm, CodeBattery, false},
		{"電池より、確かめが要る分類を先に出す", "battery", "clear", text("brand"), LevelConfirm, "brand", true},
		{"下げた block は、電池より先に出す", "medicine", "possible", text(CodeBattery), LevelConfirm, "medicine", true},
		{"返品に応じない記載は、言葉だけで block", "none", "clear", text(CodeNoReturnClause), LevelBlock, CodeNoReturnClause, false},
		{"返品に応じない記載は、AI の分類としては受け取らない", "no_return_clause", "clear", nil, LevelNone, "", false},
	}
	for _, c := range cases {
		r := Decide(c.aiCode, c.certainty, c.hits)
		if r.Level != c.level || r.Code != c.code || r.NeedsConfirmation() != c.confirm {
			t.Errorf("%s: got %+v (needs confirmation %v)", c.name, r, r.NeedsConfirmation())
		}
		if (r.Level == LevelNone) != (r.Label == "" && r.Message == "" && r.Ask == "" && r.Code == "") {
			t.Errorf("%s: none must have empty fields, others must be filled: %+v", c.name, r)
		}
		if r.Level == LevelConfirm && r.Ask == "" {
			t.Errorf("%s: confirm needs something to ask: %+v", c.name, r)
		}
		if r.Level == LevelBlock && r.Ask != "" {
			t.Errorf("%s: block has nothing to ask: %+v", c.name, r)
		}
	}
	// 文は分類の定義から: block は理由、下げたときは「当てはまらないこと」を確かめてもらう
	if r := Decide("medicine", "clear", nil); r.Label != "医薬品" || r.Message != "医薬品は、法律で許可のない人が売ることができません。" {
		t.Errorf("medicine = %+v", r)
	}
	if r := Decide("medicine", "possible", nil); r.Ask != "この商品が「医薬品」に当てはまらないことを確かめてください。" {
		t.Errorf("downgraded medicine = %+v", r)
	}
}

// 探しものには block だけを使う。出品だけの分類（返品に応じない記載・写真の個人情報）は見ない。
func TestDecideIntent(t *testing.T) {
	if r := DecideIntent("", "", CheckText("ライブのチケットを探しています")); !r.Blocked() || r.Code != "ticket" {
		t.Errorf("ticket intent = %+v", r)
	}
	if r := DecideIntent("alcohol", "clear", nil); !r.Blocked() {
		t.Errorf("ai block = %+v", r)
	}
	for name, r := range map[string]Restriction{
		"confirm は使わない":        DecideIntent("brand", "clear", CheckText("シャネルの香水がほしい")),
		"possible の block は通す": DecideIntent("medicine", "possible", nil),
		"電池は通す":                DecideIntent("", "", CheckText("モバイルバッテリーならなんでも")),
		"返品の記載は探しものでは見ない":      DecideIntent("", "", CheckText("返品不可でも構いません")),
		"写真の個人情報は探しものでは見ない":    DecideIntent("personal_info", "clear", nil),
	} {
		if r != NoRestriction {
			t.Errorf("%s: got %+v", name, r)
		}
	}
}

func TestRestrictionDefinitions(t *testing.T) {
	seen := map[RestrictionCode]bool{}
	for _, d := range Restrictions {
		if seen[d.Code] {
			t.Errorf("duplicate code %s", d.Code)
		}
		seen[d.Code] = true
		if d.Label == "" || d.LabelEn == "" || d.Reason == "" || d.ReasonEn == "" || len(d.Examples) == 0 || len(d.Examples) != len(d.ExamplesEn) {
			t.Errorf("%s: incomplete definition", d.Code)
		}
		if (d.Level == LevelConfirm) != (d.Ask != "" && d.AskEn != "") {
			t.Errorf("%s: only confirm has something to ask", d.Code)
		}
	}
	for _, r := range textRules {
		if !seen[r.code] {
			t.Errorf("text rule for unknown code %s", r.code)
		}
		for _, w := range append(append([]string{}, r.words...), r.except...) {
			if w != foldText(w) {
				t.Errorf("%s: word %q must be written folded (%q)", r.code, w, foldText(w))
			}
		}
	}
	codes := AIRestrictionCodes(false)
	if codes[0] != "none" || len(codes) != len(Restrictions) { // none を足して、言葉だけの分類（no_return_clause）を引く
		t.Errorf("ai codes = %v", codes)
	}
	for _, c := range AIRestrictionCodes(true) {
		if c == "personal_info" || c == string(CodeNoReturnClause) {
			t.Errorf("intent codes must not include %s", c)
		}
	}
}
