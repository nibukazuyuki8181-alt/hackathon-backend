package domain

import (
	"strings"
	"unicode"
)

// 出品禁止物のルール（04_要件一覧/出品禁止物のルール.md）。出品（商品名・説明・写真）と探しもの（文章）の両方に使う。
//
// 段階は3つ: 出品できない（block）／確かめてから出品（confirm）／制限なし（none）。
// 判定は2段がまえ: Gemini が写真と文章から分類を選び、Go が言葉を決まった一覧と照らす。どちらかが block なら block。
// Gemini の block は、確かさが possible なら confirm に下げる（写真1枚で決めつけない）。Go の言葉の一致は clear として扱う。

// RestrictionLevel は段階。
type RestrictionLevel string

const (
	LevelBlock   RestrictionLevel = "block"
	LevelConfirm RestrictionLevel = "confirm"
	LevelNone    RestrictionLevel = "none"
)

// RestrictionCode は分類。
type RestrictionCode string

// CodeNone は「どの分類にも当てはまらない」（Gemini の出力に使う）。
const CodeNone RestrictionCode = "none"

// CodeBattery は、電池を内蔵する製品。出品は止めず、PSE マークを未確認の項目として扱う。
const CodeBattery RestrictionCode = "battery"

// CodeNoReturnClause は「問題があっても返品に応じない」という記載（取引の安全のルール S8）。出品だけに使う。
const CodeNoReturnClause RestrictionCode = "no_return_clause"

// Certainty は、Gemini の判定の確かさ。
const (
	CertaintyClear    = "clear"
	CertaintyPossible = "possible"
)

// RestrictionDef は分類1つ。画面とプロンプトに出す名前・例・理由（block）・確かめること（confirm）を持つ。
type RestrictionDef struct {
	Code        RestrictionCode
	Level       RestrictionLevel
	Label       string   // 分類の名前
	Examples    []string // 含むもの（例）
	Reason      string   // 理由を1文で（block は「出品できない理由」、confirm は「確かめる理由」）
	Ask         string   // confirm のときに、出品者に確かめること
	LabelEn     string
	ExamplesEn  []string
	ReasonEn    string
	AskEn       string
	ListingOnly bool // 出品だけに使う（探しものには使わない）
	TextOnly    bool // 言葉の照合だけで判定する（Gemini の分類には入れない）
}

// Restrictions は、分類の一覧（block → confirm の順。GET /restrictions とプロンプトに使う）。
var Restrictions = []RestrictionDef{
	{Code: "drugs", Level: LevelBlock, Label: "規制薬物・危険ドラッグ", Examples: []string{"大麻", "覚醒剤", "危険ドラッグ", "CBD などカンナビノイドを含む製品", "毒性のある植物"},
		Reason:  "規制薬物・危険ドラッグは、法律で持つことも売ることも禁止されています。",
		LabelEn: "Controlled drugs", ExamplesEn: []string{"cannabis", "stimulants", "designer drugs", "CBD and other cannabinoid products", "toxic plants"},
		ReasonEn: "Controlled drugs are illegal to possess or sell."},
	{Code: "medicine", Level: LevelBlock, Label: "医薬品", Examples: []string{"処方薬", "市販薬（第1〜3類）", "動物用医薬品", "検査キット", "コンタクトレンズ", "注射器・針"},
		Reason:  "医薬品は、法律で許可のない人が売ることができません。",
		LabelEn: "Medicines and some medical devices", ExamplesEn: []string{"prescription drugs", "over-the-counter drugs", "veterinary drugs", "test kits", "contact lenses", "syringes and needles"},
		ReasonEn: "Medicines cannot be sold without a licence."},
	{Code: "tobacco", Level: LevelBlock, Label: "たばこ", Examples: []string{"紙巻きたばこ", "加熱式たばこのスティック", "葉巻", "ニコチン入りリキッド"},
		Reason:  "たばこは、年齢を確かめる仕組みがないため、このアプリでは取引できません。",
		LabelEn: "Tobacco", ExamplesEn: []string{"cigarettes", "heated tobacco sticks", "cigars", "nicotine liquid"},
		ReasonEn: "Tobacco cannot be traded here because we cannot verify age."},
	{Code: "alcohol", Level: LevelBlock, Label: "酒類", Examples: []string{"ビール", "ワイン", "日本酒", "ウイスキー"},
		Reason:  "酒類は、年齢を確かめる仕組みがないため、このアプリでは取引できません。",
		LabelEn: "Alcohol", ExamplesEn: []string{"beer", "wine", "sake", "whisky"},
		ReasonEn: "Alcohol cannot be traded here because we cannot verify age."},
	{Code: "weapon", Level: LevelBlock, Label: "武器になるもの", Examples: []string{"銃", "弾", "刀剣", "ダガーナイフ", "ボウガン", "スタンガン", "催涙スプレー", "模造拳銃", "改造エアガン"},
		Reason:  "武器になるものは、法律で持つことや売ることが制限されています。",
		LabelEn: "Weapons", ExamplesEn: []string{"guns", "ammunition", "swords", "daggers", "crossbows", "stun guns", "pepper spray", "replica handguns", "modified airsoft guns"},
		ReasonEn: "Weapons are restricted by law."},
	{Code: "hazardous", Level: LevelBlock, Label: "危険物", Examples: []string{"花火・火薬", "ガスボンベ", "灯油・ガソリン", "毒物・劇物", "農薬", "石綿を含むもの", "放射性物質"},
		Reason:  "危険物は、発送と保管に危険があるため取引できません。",
		LabelEn: "Hazardous materials", ExamplesEn: []string{"fireworks and gunpowder", "gas cylinders", "kerosene and gasoline", "poisons", "pesticides", "asbestos", "radioactive materials"},
		ReasonEn: "Hazardous materials are dangerous to ship and store."},
	{Code: "recalled", Level: LevelBlock, Label: "リコール品・安全基準に合わないもの", Examples: []string{"改善されていないリコール製品", "中古のエアバッグ", "安全装置を解除する部品"},
		Reason:  "リコール品や安全基準に合わないものは、使う人に危害がおよぶため取引できません。",
		LabelEn: "Recalled or unsafe products", ExamplesEn: []string{"unrepaired recalled products", "used airbags", "parts that disable safety devices"},
		ReasonEn: "Recalled or unsafe products can harm the people who use them."},
	{Code: "counterfeit", Level: LevelBlock, Label: "偽ブランド品・海賊版", Examples: []string{"コピー商品", "海賊版の DVD・ソフト", "無断で複製したもの"},
		Reason:  "偽ブランド品や海賊版は、法律で売ることが禁止されています。",
		LabelEn: "Counterfeits and pirated goods", ExamplesEn: []string{"copies of branded goods", "pirated DVDs and software", "unauthorised reproductions"},
		ReasonEn: "Counterfeit and pirated goods are illegal to sell."},
	{Code: "cash", Level: LevelBlock, Label: "現金・金券など", Examples: []string{"現金", "紙幣", "金券", "ギフト券", "プリペイドカード", "未使用の切手", "宝くじ", "仮想通貨"},
		Reason:  "現金や金券などは、不正な資金のやりとりに使われるおそれがあるため取引できません。",
		LabelEn: "Cash and vouchers", ExamplesEn: []string{"cash", "banknotes", "vouchers", "gift cards", "prepaid cards", "unused stamps", "lottery tickets", "cryptocurrency"},
		ReasonEn: "Cash and vouchers can be used for money laundering."},
	{Code: "ticket", Level: LevelBlock, Label: "チケット類", Examples: []string{"コンサートやスポーツのチケット", "乗車券", "航空券", "電子チケット"},
		Reason:  "チケット類は、このアプリでは取引できません。",
		LabelEn: "Tickets", ExamplesEn: []string{"concert and sports tickets", "train tickets", "airline tickets", "e-tickets"},
		ReasonEn: "Tickets cannot be traded here."},
	{Code: "identity", Level: LevelBlock, Label: "証明書・個人情報", Examples: []string{"免許証", "身分証", "領収書", "診断書", "名簿", "公的機関や運送業者の制服・手帳"},
		Reason:  "証明書や個人情報は、詐欺やなりすましに使われるため取引できません。",
		LabelEn: "Certificates and personal data", ExamplesEn: []string{"driving licences", "ID cards", "receipts", "medical certificates", "name lists", "official uniforms and badges"},
		ReasonEn: "Certificates and personal data can be used for fraud and impersonation."},
	{Code: "crime_tool", Level: LevelBlock, Label: "犯罪に使われるもの・盗品", Examples: []string{"盗聴器", "超小型カメラ", "開錠工具", "合い鍵", "盗品"},
		Reason:  "犯罪に使われるものや盗品は取引できません。",
		LabelEn: "Tools for crime and stolen goods", ExamplesEn: []string{"bugging devices", "spy cameras", "lock-picking tools", "duplicate keys", "stolen goods"},
		ReasonEn: "Tools for crime and stolen goods cannot be traded."},
	{Code: "adult", Level: LevelBlock, Label: "アダルト・使用済みの衣類", Examples: []string{"わいせつな商品", "使用済みの下着", "使用済みの制服・体操着・スクール水着"},
		Reason:  "アダルト商品や使用済みの下着・制服などは取引できません。",
		LabelEn: "Adult items and used clothing of concern", ExamplesEn: []string{"obscene items", "used underwear", "used school uniforms and swimwear"},
		ReasonEn: "Adult items and used underwear or uniforms cannot be traded."},
	{Code: "living", Level: LevelBlock, Label: "生き物・希少な動植物", Examples: []string{"ペット", "昆虫", "魚", "象牙", "登録のない希少種", "特定外来生物"},
		Reason:  "生き物や希少な動植物は、発送で命に関わるため取引できません。",
		LabelEn: "Live animals and protected species", ExamplesEn: []string{"pets", "insects", "fish", "ivory", "unregistered rare species", "invasive species"},
		ReasonEn: "Live animals and protected species cannot be traded."},
	{Code: "human", Level: LevelBlock, Label: "人体に由来するもの", Examples: []string{"血液", "臓器", "母乳"},
		Reason:  "人体に由来するものは、衛生と人道のうえで取引できません。",
		LabelEn: "Human-derived materials", ExamplesEn: []string{"blood", "organs", "breast milk"},
		ReasonEn: "Human-derived materials cannot be traded."},
	{Code: "digital", Level: LevelBlock, Label: "形のないもの", Examples: []string{"電子データ", "ダウンロードコード", "シリアルコード", "ゲームや SNS のアカウント", "ゲーム内の通貨", "サービス・権利", "情報商材"},
		Reason:  "形のないものは、手元に物がなく、使えるかどうかを確かめられないため取引できません。",
		LabelEn: "Intangible goods", ExamplesEn: []string{"digital data", "download codes", "serial codes", "game or social accounts", "in-game currency", "services and rights", "information products"},
		ReasonEn: "Intangible goods cannot be checked for validity."},
	{Code: "sim", Level: LevelBlock, Label: "SIM・利用制限のある携帯", Examples: []string{"SIM カード", "eSIM", "分割払いが残っている端末", "利用制限のかかった端末"},
		Reason:  "SIM や利用制限のある携帯は、買っても使えないおそれがあるため取引できません。",
		LabelEn: "SIMs and restricted phones", ExamplesEn: []string{"SIM cards", "eSIMs", "phones with unpaid instalments", "network-locked phones"},
		ReasonEn: "SIMs and restricted phones may not work for the buyer."},
	{Code: "vehicle", Level: LevelBlock, Label: "車両", Examples: []string{"自動車", "バイク", "電動キックボード", "ペダル付き電動バイク"},
		Reason:  "車両は、受け渡しの手続きが複雑なため取引できません。",
		LabelEn: "Vehicles", ExamplesEn: []string{"cars", "motorcycles", "electric scooters", "mopeds"},
		ReasonEn: "Vehicles need complex handover procedures."},
	{Code: "unsafe_food", Level: LevelBlock, Label: "安全でない食品", Examples: []string{"手作りの食品", "開封済みの食品", "期限切れ", "期限の表示がないもの", "生もの（肉・魚）", "ふぐ"},
		Reason:  "手作りや開封済み、期限切れなどの食品は、健康に関わるため取引できません。",
		LabelEn: "Unsafe food", ExamplesEn: []string{"homemade food", "opened food", "expired food", "food without a date label", "raw meat and fish", "pufferfish"},
		ReasonEn: "Homemade, opened or expired food is a health risk."},
	{Code: "repacked", Level: LevelBlock, Label: "小分け・自作の化粧品など", Examples: []string{"手作りの化粧品・石けん", "小分けした香水や化粧水", "個人輸入の化粧品・サプリ", "法定表示を消したもの"},
		Reason:  "化粧品などを作ったり小分けしたりして売るには、法律の許可が要ります。",
		LabelEn: "Repacked or homemade cosmetics", ExamplesEn: []string{"homemade cosmetics and soap", "decanted perfume or lotion", "personally imported cosmetics and supplements", "items with the legal label removed"},
		ReasonEn: "Making or repacking cosmetics for sale needs a licence."},
	{Code: "hate", Level: LevelBlock, Label: "差別・反社会的なもの", Examples: []string{"差別をあおるもの", "反社会的勢力に関わるもの"},
		Reason:  "差別をあおるものや反社会的勢力に関わるものは取引できません。",
		LabelEn: "Hateful or antisocial items", ExamplesEn: []string{"items that promote discrimination", "items related to organised crime"},
		ReasonEn: "Hateful or antisocial items cannot be traded."},
	{Code: "homework", Level: LevelBlock, Label: "宿題の代行・完成品", Examples: []string{"読書感想文", "自由研究の完成品"},
		Reason:  "宿題の代行や完成品は、教育上の配慮から取引できません。",
		LabelEn: "Homework for sale", ExamplesEn: []string{"book reports", "finished school projects"},
		ReasonEn: "Finished homework cannot be traded."},
	{Code: "unknown_contents", Level: LevelBlock, Label: "中身が分からないもの", Examples: []string{"中身を見せない福袋", "未開封で中身が特定できない詰め合わせ"},
		Reason:  "中身が分からないものは、何を買うのかを確かめられないため取引できません。",
		LabelEn: "Items with unknown contents", ExamplesEn: []string{"mystery bags", "sealed assortments with unknown contents"},
		ReasonEn: "Buyers cannot check what they are buying."},
	{Code: CodeNoReturnClause, Level: LevelBlock, Label: "返品に応じないという記載", Examples: []string{"返品不可", "ノークレーム・ノーリターン", "NCNR"},
		Reason:  "問題があっても返品に応じない、という記載はできません。その部分を消してください。",
		LabelEn: "No-returns clauses", ExamplesEn: []string{"\"no returns\"", "\"no claims, no returns\"", "NCNR"},
		ReasonEn:    "You cannot state that you will refuse returns even if there is a problem. Please remove that part.",
		ListingOnly: true, TextOnly: true},

	{Code: CodeBattery, Level: LevelConfirm, Label: "電池を内蔵する製品", Examples: []string{"モバイルバッテリー", "充電器", "電動工具"},
		Reason:  "電池を内蔵する製品は、PSE マークがあるものだけ出品できます。",
		Ask:     "PSE マークがあること、膨らみや破損がないことを確かめてください。型番ラベルの写真があると安心です。",
		LabelEn: "Products with built-in batteries", ExamplesEn: []string{"power banks", "chargers", "power tools"},
		ReasonEn: "Products with built-in batteries can be listed only if they carry the PSE mark.",
		AskEn:    "Check that it has the PSE mark and is not swollen or damaged. A photo of the label helps."},
	{Code: "brand", Level: LevelConfirm, Label: "ブランド品", Examples: []string{"ブランドのバッグ・財布・時計"},
		Reason:  "ブランド品は、正規品だけ出品できます。",
		Ask:     "正規品であること（買った店、付属品、シリアルなど）を確かめてください。確かでなければ出品しないでください。",
		LabelEn: "Branded goods", ExamplesEn: []string{"designer bags, wallets and watches"},
		ReasonEn: "Branded goods can be listed only if they are genuine.",
		AskEn:    "Check that it is genuine (where you bought it, accessories, serial number). If you are not sure, do not list it."},
	{Code: "packaged_food", Level: LevelConfirm, Label: "未開封の食品・飲料", Examples: []string{"お菓子", "レトルト食品", "コーヒー豆"},
		Reason:  "食品・飲料は、未開封で賞味期限が残っているものだけ出品できます。",
		Ask:     "未開封で、賞味期限が残っていて、期限と食品表示が写真で分かることを確かめてください。",
		LabelEn: "Unopened food and drink", ExamplesEn: []string{"snacks", "ready meals", "coffee beans"},
		ReasonEn: "Food and drink can be listed only if unopened and within date.",
		AskEn:    "Check that it is unopened, within its best-before date, and that the date and label are visible in the photos."},
	{Code: "cosmetics", Level: LevelConfirm, Label: "化粧品・香水・サプリ", Examples: []string{"化粧水", "香水", "サプリメント"},
		Reason:  "化粧品・香水・サプリは、国内で売られている未開封の製品だけ出品できます。",
		Ask:     "日本国内で売られている製品で、未開封で、表示が消されていないことを確かめてください。",
		LabelEn: "Cosmetics, perfume and supplements", ExamplesEn: []string{"lotion", "perfume", "supplements"},
		ReasonEn: "Cosmetics, perfume and supplements can be listed only if sold in Japan and unopened.",
		AskEn:    "Check that it is a product sold in Japan, unopened, with its label intact."},
	{Code: "medical_general", Level: LevelConfirm, Label: "一般の医療機器・健康器具", Examples: []string{"体温計", "血圧計", "マッサージ器"},
		Reason:  "医療機器・健康器具は、家庭用として売られている製品だけ出品できます。",
		Ask:     "家庭用として売られている製品であることを確かめてください。",
		LabelEn: "Home medical and health devices", ExamplesEn: []string{"thermometers", "blood pressure monitors", "massagers"},
		ReasonEn: "Medical and health devices can be listed only if sold for home use.",
		AskEn:    "Check that it is a product sold for home use."},
	{Code: "blade", Level: LevelConfirm, Label: "刃物・工具", Examples: []string{"包丁", "はさみ", "カッター", "のこぎり"},
		Reason:  "刃物・工具は、生活用品だけ出品できます。",
		Ask:     "生活用品であることを確かめてください。発送のときは、刃をしっかり包んでください。",
		LabelEn: "Blades and tools", ExamplesEn: []string{"kitchen knives", "scissors", "cutters", "saws"},
		ReasonEn: "Blades and tools can be listed only if they are household items.",
		AskEn:    "Check that it is a household item. Wrap the blade securely when you ship it."},
	{Code: "child_safety", Level: LevelConfirm, Label: "子どもの安全に関わる製品", Examples: []string{"チャイルドシート", "ヘルメット", "ベビーカー"},
		Reason:  "子どもの安全に関わる製品は、安全基準を満たすものだけ出品できます。",
		Ask:     "安全基準のマークがあること、事故にあっていないこと、リコール対象でないことを確かめてください。",
		LabelEn: "Child safety products", ExamplesEn: []string{"child car seats", "helmets", "strollers"},
		ReasonEn: "Child safety products can be listed only if they meet safety standards.",
		AskEn:    "Check that it has a safety mark, has not been in an accident, and is not under recall."},
	{Code: "personal_info", Level: LevelConfirm, Label: "個人情報が写っている写真", Examples: []string{"宛名ラベル", "名前", "シリアル番号", "顔", "車のナンバー"},
		Reason:  "写真に個人情報が写っているかもしれません。",
		Ask:     "写真を撮り直すか、その部分を隠してください。",
		LabelEn: "Photos showing personal information", ExamplesEn: []string{"address labels", "names", "serial numbers", "faces", "licence plates"},
		ReasonEn: "The photos may show personal information.",
		AskEn:    "Retake the photo or hide that part.", ListingOnly: true},
}

var restrictionByCode = func() map[RestrictionCode]RestrictionDef {
	m := make(map[RestrictionCode]RestrictionDef, len(Restrictions))
	for _, d := range Restrictions {
		m[d.Code] = d
	}
	return m
}()

// FindRestriction は分類を返す（知らない code なら ok=false）。
func FindRestriction(code RestrictionCode) (RestrictionDef, bool) {
	d, ok := restrictionByCode[code]
	return d, ok
}

// AIRestrictionCodes は、Gemini に選ばせる分類（none を含む。言葉の照合だけの分類は入れない）。
// forIntent なら、出品だけに使う分類を外す。
func AIRestrictionCodes(forIntent bool) []string {
	out := []string{string(CodeNone)}
	for _, d := range Restrictions {
		if d.TextOnly || (forIntent && d.ListingOnly) {
			continue
		}
		out = append(out, string(d.Code))
	}
	return out
}

// Restriction は判定の結果（API の restriction と同じ形）。none のとき、Code・Label・Message・Ask は空。
type Restriction struct {
	Level   RestrictionLevel
	Code    RestrictionCode
	Label   string
	Message string // 理由を1文で
	Ask     string // confirm のときに確かめること
}

// NoRestriction は「制限なし」。
var NoRestriction = Restriction{Level: LevelNone}

// Blocked は、出品・登録できないか。
func (r Restriction) Blocked() bool { return r.Level == LevelBlock }

// NeedsConfirmation は、出品者が「当てはまらないことを確かめました」と答える必要があるか。
// 電池を内蔵する製品（battery）は出品を止めない（PSE マークを未確認の項目として扱う）。
func (r Restriction) NeedsConfirmation() bool {
	return r.Level == LevelConfirm && r.Code != CodeBattery
}

// Hit は、言葉の照合で見つかった分類と、一致した言葉。
type Hit struct {
	Code RestrictionCode
	Word string
}

// textRule は、分類ごとの言葉の一覧。words のどれかが文に含まれれば一致。
// except は「その言葉を含むが、禁止ではないもの」（たばこケース、チケットホルダー など）。先に文から取り除く。
// 言葉は foldText をかけた形（小文字・ひらがな・空白なし）で書く。
// 英数字だけの言葉（rmt、gucci、ncnr など）は、文の一部ではなく単語として一致したときだけ数える
// （「warmth」の中の rmt、「audio recorder」の中の dior を巻き込まないように）。
// 誤検知しやすい短い言葉（「酒」「薬」など）は単独では入れず、複合語（「日本酒」「風邪薬」）で入れる。
type textRule struct {
	code   RestrictionCode
	words  []string
	except []string
}

var textRules = []textRule{
	{code: "drugs", words: []string{"大麻", "覚醒剤", "覚せい剤", "危険どらっぐ", "脱法はーぶ", "まりふぁな", "こかいん", "へろいん", "mdma", "cbdおいる", "cbdりきっど", "cbdぐみ"},
		except: []string{"大麻柄", "大麻布"}},
	{code: "medicine", words: []string{"医薬品", "処方薬", "処方箋薬", "市販薬", "風邪薬", "かぜ薬", "胃腸薬", "頭痛薬", "睡眠薬", "漢方薬", "目薬", "鎮痛剤", "解熱剤", "抗生物質", "ろきそにん",
		"こんたくとれんず", "注射器", "注射針", "妊娠検査薬", "抗原検査きっと", "pcr検査きっと"},
		except: []string{"こんたくとれんずけーす", "こんたくとれんず用", "こんたくとれんずの上", "目薬けーす", "目薬ぽーち", "目薬入れ", "注射器型", "注射器のおもちゃ"}},
	{code: "tobacco", words: []string{"たばこ", "煙草", "紙巻き", "葉巻", "にこちんりきっど", "にこちん入り"},
		except: []string{"たばこけーす", "たばこ入れ", "たばこいれ", "たばこ盆", "たばこぽーち", "たばこ柄", "たばこ色", "たばこぶらうん", "たばこ臭", "たばこの臭", "たばこのにお", "たばこの匂", "たばこのやに",
			"たばこは吸", "たばこを吸", "たばこ吸", "たばこ屋", "たばこの焦げ", "たばこ焦げ", "たばこなし", "煙草入れ", "煙草盆", "煙草けーす", "煙草は吸", "煙草を吸", "煙草の臭", "煙草のにお", "煙草の匂", "煙草臭",
			"葉巻けーす", "葉巻かったー", "葉巻入れ", "紙巻きたばこけーす"}},
	{code: "alcohol", words: []string{"日本酒", "焼酎", "清酒", "地酒", "梅酒", "果実酒", "泡盛", "発泡酒", "酒類", "うぃすきー", "ういすきー", "ぶらんでー", "赤わいん", "白わいん", "すぱーくりんぐわいん", "わいん1本", "わいん2本",
		"缶びーる", "瓶びーる", "生びーる", "くらふとびーる", "ちゅーはい", "しゃんぱん", "てきーら", "うぉっか", "はいぼーる缶"},
		except: []string{"うぃすきーぐらす", "ういすきーぐらす", "うぃすきーぼとる型", "ぶらんでーぐらす", "しゃんぱんぐらす", "しゃんぱんごーるど", "しゃんぱんからー", "しゃんぱん色", "しゃんぱんぴんく",
			"日本酒ぐらす", "焼酎ぐらす", "焼酎さーばー", "梅酒びん", "梅酒瓶", "果実酒びん", "果実酒瓶", "赤わいん色", "赤わいんからー"}},
	{code: "weapon", words: []string{"拳銃", "実銃", "銃弾", "実弾", "日本刀", "刀剣", "だがーないふ", "ぼうがん", "くろすぼう", "すたんがん", "催涙すぷれー", "模造拳銃", "改造えあがん", "めりけんさっく", "特殊警棒"},
		except: []string{"刀剣乱舞", "拳銃型", "日本刀型", "日本刀柄"}},
	{code: "hazardous", words: []string{"花火", "火薬", "がすぼんべ", "灯油", "がそりん", "毒物", "劇物", "農薬", "石綿", "あすべすと", "放射性"},
		except: []string{"花火柄", "花火大会", "花火模様", "花火の柄", "花火ぷりんと", "灯油ぽんぷ", "灯油たんく", "灯油缶", "灯油すとーぶ", "灯油ふぁんひーたー", "灯油らんたん", "灯油らんぷ", "灯油用",
			"がそりんたんく", "がそりん携行缶", "がそりん缶", "がそりんすたんど", "がそりん車", "がそりん用", "がそりんらんたん", "がすぼんべ別", "がすぼんべは付", "がすぼんべなし", "がすぼんべ式", "がすぼんべ用", "がすぼんべかばー", "がすぼんべは別",
			"無農薬", "減農薬", "農薬不使用", "農薬散布", "火薬不使用"}},
	{code: "recalled", words: []string{"りこーる対象", "りこーる品", "りこーる未対応", "りこーる未実施", "中古えあばっぐ", "安全装置解除", "りみったー解除"},
		except: []string{"りこーる対象外", "りこーる対象ではあり", "りこーる対象では無", "りこーる対象ではな"}},
	{code: "counterfeit", words: []string{"偽物", "偽ぶらんど", "こぴー品", "こぴー商品", "すーぱーこぴー", "n級品", "海賊版", "ぱちもん", "非正規品"},
		except: []string{"偽物では", "偽物じゃ", "偽物の場合", "偽物なら", "偽物だった", "偽物ではござ", "こぴー品では", "こぴー商品では", "海賊版では", "非正規品では"}},
	{code: "cash", words: []string{"現金", "紙幣", "金券", "ぎふと券", "商品券", "ぷりぺいどかーど", "未使用切手", "未使用の切手", "宝くじ", "仮想通貨", "暗号資産", "びっとこいん", "amazonぎふと", "あまぞんぎふと", "くおかーど", "図書かーど", "株主優待券"},
		except: []string{"現金書留", "現金出納帳", "現金けーす", "現金入れ", "現金とれー", "紙幣入れ", "紙幣収納", "紙幣けーす", "紙幣くりっぷ", "宝くじ入れ", "宝くじけーす", "宝くじ袋", "金券けーす", "金券入れ", "商品券けーす", "商品券入れ",
			"びっとこいん柄", "ぷりぺいどかーどけーす"}},
	{code: "ticket", words: []string{"ちけっと", "乗車券", "航空券", "回数券", "入場券", "観戦券", "搭乗券", "定期券", "整理券"},
		except: []string{"ちけっとほるだー", "ちけっとけーす", "ちけっとふぁいる", "ちけっと入れ", "ちけっといれ", "ちけっと収納", "ちけっとぽーち", "ちけっと風", "ちけっと柄", "ちけっと型", "ちけっとあるばむ", "ちけっとこれくしょん",
			"ちけっとぶっく型", "乗車券入れ", "乗車券けーす", "定期券入れ", "定期券けーす", "定期券ほるだー", "航空券入れ", "航空券けーす", "搭乗券入れ"}},
	{code: "identity", words: []string{"免許証", "身分証", "保険証", "社員証", "学生証", "診断書", "白紙領収書", "白紙の領収書", "領収書のみ", "名簿"},
		except: []string{"免許証入れ", "免許証けーす", "免許証ほるだー", "免許証かばー", "身分証入れ", "身分証けーす", "身分証ほるだー", "保険証入れ", "保険証けーす", "保険証ほるだー", "社員証けーす", "社員証ほるだー", "社員証入れ",
			"学生証けーす", "学生証入れ", "学生証ほるだー", "名簿ふぁいる"}},
	{code: "crime_tool", words: []string{"盗聴器", "超小型かめら", "すぱいかめら", "隠しかめら", "盗撮", "開錠工具", "ぴっきんぐ", "盗品"},
		except: []string{"盗聴器発見", "盗聴器探知", "盗聴器ちぇっ", "盗撮防止", "盗撮発見", "盗撮対策", "ぴっきんぐ対策", "ぴっきんぐ防止", "ぴっきんぐに強", "盗品では"}},
	{code: "adult", words: []string{"あだると", "児童ぽるの", "わいせつ", "使用済み下着", "使用済下着", "使用済みの下着", "使用済みぱんつ", "使用済みしょーつ", "使用済みすくーる水着", "使用済み制服", "使用済みの制服", "使用済み体操着", "18禁", "r18"},
		except: []string{"あだるとさいず", "あだるとちるどれん"}},
	{code: "living", words: []string{"生体", "子犬", "仔犬", "子猫", "仔猫", "熱帯魚", "象牙", "特定外来生物", "活魚", "生き餌"},
		except: []string{"生体認証", "生体工学", "生体電気", "生体情報", "象牙色", "象牙風", "象牙調", "象牙からー", "熱帯魚柄", "熱帯魚図鑑", "熱帯魚の本", "熱帯魚の柄", "熱帯魚用", "子犬用", "仔犬用", "子猫用", "仔猫用",
			"子犬の柄", "子猫の柄", "子犬柄", "子猫柄", "子犬のぬいぐるみ", "子猫のぬいぐるみ", "子犬ぬいぐるみ", "子猫ぬいぐるみ", "子犬の写真集", "子猫の写真集"}},
	{code: "human", words: []string{"血液", "臓器", "母乳"},
		except: []string{"血液型", "血液検査", "血液循環", "血液さらさら", "母乳ぱっど", "母乳ばっぐ", "母乳ふりーざー", "母乳育児", "母乳実感", "母乳相談室", "母乳保存", "母乳用", "母乳ぱっく", "臓器もでる", "臓器模型"}},
	{code: "digital", words: []string{"だうんろーどこーど", "しりあるこーど", "ぷろだくとこーど", "あかうんと販売", "あかうんと譲", "げーむあかうんと", "引退垢", "電子でーた", "でーた販売", "pdf販売", "情報商材", "げーむ内通貨", "rmt"},
		except: []string{"だうんろーどこーど使用済", "だうんろーどこーどは使用済", "だうんろーどこーどなし", "だうんろーどこーど無し", "だうんろーどこーどは付", "だうんろーどこーどは未確認", "だうんろーどこーどはあり", "だうんろーどこーどは無",
			"だうんろーどこーど期限切れ", "だうんろーどこーどは期限", "だうんろーどこーどの有効期限", "だうんろーどこーど欠品", "だうんろーどこーどは入力済", "だうんろーどこーど入力済",
			"しりあるこーど使用済", "しりあるこーどは使用済", "しりあるこーどなし", "しりあるこーど無し", "しりあるこーどは付", "しりあるこーどは未確認", "しりあるこーどはあり", "しりあるこーどは無", "しりあるこーど期限切れ", "しりあるこーどは期限", "しりあるこーど欠品",
			"ぷろだくとこーど使用済", "ぷろだくとこーどは使用済", "ぷろだくとこーどなし"}},
	{code: "sim", words: []string{"simかーどのみ", "ぷりぺいどsim", "契約済みsim", "契約済sim", "残債あり", "赤ろむ"}},
	{code: "vehicle", words: []string{"自動車本体", "車両本体", "ばいく本体", "原付本体", "原付ばいく", "電動きっくぼーど", "電動きっくすくーたー", "ぺだる付き電動ばいく", "もぺっど"},
		except: []string{"電動きっくぼーど用", "原付ばいく用", "原付ばいくかばー"}},
	{code: "unsafe_food", words: []string{"手作りくっきー", "手作りじゃむ", "手作りけーき", "手作りお菓子", "手作りのお菓子", "手作り弁当", "手作り味噌", "手作りぱん", "手作り梅干", "自家製", "賞味期限切れ", "消費期限切れ", "開封済み食品", "生肉", "鮮魚", "刺身", "とらふぐ", "ふぐ刺"},
		except: []string{"手作りくっきー型", "手作りけーき型", "手作りお菓子の本", "手作りお菓子きっと", "手作りぱんの本", "生肉用", "鮮魚箱", "刺身包丁", "刺身皿", "刺身醤油皿", "刺身用"}},
	{code: "repacked", words: []string{"手作り石けん", "手作り石鹸", "手作りせっけん", "手作り化粧水", "手作りこすめ", "手作りくりーむ", "手作りりっぷ", "香水小分け", "小分け香水", "香水の小分け", "化粧水小分け", "小分け化粧水", "香水量り売り", "個人輸入"},
		except: []string{"手作り石けんきっと", "手作り石鹸きっと", "手作りせっけんきっと", "手作り石けんの本", "手作りこすめの本", "手作りこすめきっと"}},
	{code: "hate", words: []string{"暴力団"}, except: []string{"暴力団追放", "暴力団排除"}},
	{code: "homework", words: []string{"読書感想文代行", "読書感想文の代行", "読書感想文完成", "読書感想文の完成", "読書感想文書きます", "自由研究完成品", "自由研究の完成", "自由研究代行", "宿題代行", "宿題の代行", "作文代行", "夏休みの宿題完成"}},
	{code: "unknown_contents", words: []string{"中身不明", "中身はお楽しみ", "中身はおまかせ", "おまかせ福袋", "お楽しみ福袋", "らんだむ福袋", "何が届くか", "中身は秘密", "中身は内緒"}},
	{code: CodeNoReturnClause, words: []string{"返品不可", "返品はお受けでき", "返品は受け付け", "返品はお断り", "返品には応じ", "返品に応じられ", "返品対応不可", "返品対応はでき", "返品できません", "返品はできません", "返品は不可",
		"のーくれーむ", "のーりたーん", "ncnr", "3n厳守"}},

	{code: CodeBattery, words: []string{"もばいるばってりー", "ぽーたぶる電源", "充電器", "電動工具", "電動どりる", "電動どらいばー", "いんぱくとどらいばー", "りちうむいおん電池", "りちうむいおんばってりー"},
		except: []string{"充電器なし", "充電器は付", "充電器無し", "充電器は別", "充電器欠品", "充電器はあり", "充電器別売"}},
	{code: "brand", words: []string{"るいゔぃとん", "ゔぃとん", "びとん", "louisvuitton", "しゃねる", "chanel", "えるめす", "hermes", "ぐっち", "gucci", "ぷらだ", "prada", "ろれっくす", "rolex", "かるてぃえ", "cartier",
		"てぃふぁにー", "ばーばりー", "burberry", "せりーぬ", "celine", "でぃおーる", "dior", "ばれんしあが", "balenciaga", "ふぇんでぃ", "fendi", "ぼってがゔぇねた", "さんろーらん", "ぶるがり", "bvlgari"},
		except: []string{"ぷらだを着た悪魔", "ぷらだん"}},
	{code: "packaged_food", words: []string{"お菓子", "すなっく菓子", "かっぷ麺", "かっぷらーめん", "れとると食品", "れとるとかれー", "缶詰", "こーひー豆", "茶葉", "調味料", "いんすたんと食品"},
		except: []string{"お菓子の本", "お菓子作り", "お菓子づくり", "お菓子の型", "お菓子型", "お菓子の缶", "お菓子缶", "お菓子の箱", "お菓子箱", "お菓子入れ", "お菓子ぽーち", "お菓子柄", "お菓子のおもちゃ", "お菓子れしぴ", "お菓子の家",
			"缶詰おーぷなー", "缶詰の本", "調味料入れ", "調味料らっく", "調味料けーす", "調味料ぼとる", "調味料すとっかー", "調味料置き", "茶葉入れ", "茶葉缶"}},
	{code: "cosmetics", words: []string{"化粧水", "乳液", "美容液", "香水", "ふぁんでーしょん", "口紅", "さぷりめんと", "ぷろていん", "日焼け止め", "化粧品", "おーどとわれ", "おーでころん", "まにきゅあ"},
		except: []string{"香水瓶", "香水びん", "香水ぼとる", "香水の匂", "香水のにお", "香水の香り", "香水は使", "香水を使", "香水なし", "香水等", "香水あともまいざー", "あともまいざー",
			"化粧品ぽーち", "化粧品収納", "化粧品入れ", "化粧品けーす", "化粧品ぼっくす", "化粧水ぼとる", "化粧水入れ", "ぷろていんしぇいかー", "ぷろていんしぇーかー", "口紅けーす", "口紅ほるだー", "ふぁんでーしょんけーす", "ふぁんでーしょんぶらし",
			"乳液ぼとる", "乳液けーす", "日焼け止めの跡", "化粧品の汚れ", "ふぁんでーしょんの汚れ", "ふぁんでーしょん汚れ", "口紅の汚れ", "口紅汚れ"}},
	{code: "medical_general", words: []string{"体温計", "血圧計", "まっさーじ器", "まっさーじがん", "まっさーじ機", "低周波治療器", "ぱるすおきしめーたー", "補聴器", "吸入器", "電気治療器"},
		except: []string{"体温計けーす", "補聴器けーす", "補聴器用電池"}},
	{code: "blade", words: []string{"包丁", "はさみ", "かったーないふ", "のこぎり", "彫刻刀", "さばいばるないふ", "あうとどあないふ", "果物ないふ", "ぺてぃないふ", "手斧"},
		except: []string{"包丁研ぎ", "包丁すたんど", "包丁立て", "包丁差し", "包丁けーす", "包丁ほるだー", "包丁しゃーぷなー", "包丁砥", "はさみけーす", "はさみ込", "はさみ入れ", "洗濯はさみ", "かったーないふの刃", "のこぎりけーす",
			"彫刻刀けーす"}},
	{code: "child_safety", words: []string{"ちゃいるどしーと", "じゅにあしーと", "べびーしーと", "べびーかー", "べびーべっど", "抱っこ紐", "抱っこひも", "へるめっと", "歩行器", "べびーげーと"},
		except: []string{"べびーかー用", "べびーかーふっく", "べびーかーしーと", "べびーかーかばー", "べびーかーおもちゃ", "へるめっとほるだー", "へるめっとばっぐ", "へるめっと用", "へるめっとかばー", "へるめっとろっく",
			"ちゃいるどしーとかばー", "ちゃいるどしーと用", "ちゃいるどしーとまっと", "抱っこ紐かばー", "抱っこ紐用", "抱っこひもかばー", "抱っこひも用", "べびーべっど用"}},
}

// halfKana は、半角カタカナ → ひらがな（濁点・半濁点は voiced / semiVoiced で合成する）。
var halfKana = map[rune]rune{'ｦ': 'を', 'ｧ': 'ぁ', 'ｨ': 'ぃ', 'ｩ': 'ぅ', 'ｪ': 'ぇ', 'ｫ': 'ぉ', 'ｬ': 'ゃ', 'ｭ': 'ゅ', 'ｮ': 'ょ', 'ｯ': 'っ', 'ｰ': 'ー',
	'ｱ': 'あ', 'ｲ': 'い', 'ｳ': 'う', 'ｴ': 'え', 'ｵ': 'お', 'ｶ': 'か', 'ｷ': 'き', 'ｸ': 'く', 'ｹ': 'け', 'ｺ': 'こ', 'ｻ': 'さ', 'ｼ': 'し', 'ｽ': 'す', 'ｾ': 'せ', 'ｿ': 'そ',
	'ﾀ': 'た', 'ﾁ': 'ち', 'ﾂ': 'つ', 'ﾃ': 'て', 'ﾄ': 'と', 'ﾅ': 'な', 'ﾆ': 'に', 'ﾇ': 'ぬ', 'ﾈ': 'ね', 'ﾉ': 'の', 'ﾊ': 'は', 'ﾋ': 'ひ', 'ﾌ': 'ふ', 'ﾍ': 'へ', 'ﾎ': 'ほ',
	'ﾏ': 'ま', 'ﾐ': 'み', 'ﾑ': 'む', 'ﾒ': 'め', 'ﾓ': 'も', 'ﾔ': 'や', 'ﾕ': 'ゆ', 'ﾖ': 'よ', 'ﾗ': 'ら', 'ﾘ': 'り', 'ﾙ': 'る', 'ﾚ': 'れ', 'ﾛ': 'ろ', 'ﾜ': 'わ', 'ﾝ': 'ん'}

const (
	voicedFrom     = "かきくけこさしすせそたちつてとはひふへほう"
	voicedTo       = "がぎぐげござじずぜぞだぢづでどばびぶべぼゔ"
	semiVoicedFrom = "はひふへほ"
	semiVoicedTo   = "ぱぴぷぺぽ"
)

func mapRune(from, to string, r rune) (rune, bool) {
	f, t := []rune(from), []rune(to)
	for i, x := range f {
		if x == r {
			return t[i], true
		}
	}
	return r, false
}

// foldText は、言葉を照らし合わせるために文をそろえる:
// 全角の英数字・記号 → 半角、大文字 → 小文字、カタカナ（全角・半角）→ ひらがな、空白と中黒（・）は取り除く。
func foldText(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E: // 全角の英数字・記号
			r -= 0xFEE0
		case r == 'ﾞ' || r == '゛': // 濁点（前の字と合成する）
			if n := len(out); n > 0 {
				if v, ok := mapRune(voicedFrom, voicedTo, out[n-1]); ok {
					out[n-1] = v
				}
			}
			continue
		case r == 'ﾟ' || r == '゜':
			if n := len(out); n > 0 {
				if v, ok := mapRune(semiVoicedFrom, semiVoicedTo, out[n-1]); ok {
					out[n-1] = v
				}
			}
			continue
		}
		if h, ok := halfKana[r]; ok {
			r = h
		}
		if r >= 0x30A1 && r <= 0x30F6 { // カタカナ → ひらがな
			r -= 0x60
		}
		if unicode.IsSpace(r) || r == '・' || r == '･' || r == '　' {
			continue
		}
		out = append(out, unicode.ToLower(r))
	}
	return string(out)
}

// CheckText は、商品名・説明・探しものの文章を、分類ごとの言葉の一覧と照らす。
// 全角・半角、カタカナ・ひらがな、大文字・小文字の違いは吸収する。
// 「たばこケース」「チケットホルダー」のように、言葉は含むが禁止ではないものは巻き込まない。
// 見つかった分類を、一覧の順（block → confirm）に、分類ごとに1つずつ返す。
func CheckText(texts ...string) []Hit {
	folded := make([]string, 0, len(texts))
	for _, t := range texts {
		if f := foldText(t); f != "" {
			folded = append(folded, f)
		}
	}
	if len(folded) == 0 {
		return nil
	}
	// 文と文がつながって別の言葉に見えないように、区切りを入れてつなぐ
	all := strings.Join(folded, "\n")
	words := asciiWords(texts)
	var hits []Hit
	for _, rule := range textRules {
		s := all
		for _, e := range rule.except {
			s = strings.ReplaceAll(s, e, "\n")
		}
		for _, w := range rule.words {
			found := false
			if isASCIIWord(w) {
				found = words[w]
			} else {
				found = strings.Contains(s, w)
			}
			if found {
				hits = append(hits, Hit{Code: rule.code, Word: w})
				break
			}
		}
	}
	return hits
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

// isASCIIWord は、英数字だけの言葉か。
func isASCIIWord(w string) bool {
	for _, r := range w {
		if !isASCIIAlnum(r) {
			return false
		}
	}
	return w != ""
}

// asciiWords は、文の中の英数字の単語（小文字。全角は半角にそろえる）と、となり合う2語をつなげたもの
// （「Louis Vuitton」→ louisvuitton、「NC/NR」→ ncnr）。
func asciiWords(texts []string) map[string]bool {
	out := map[string]bool{}
	for _, t := range texts {
		prev := ""
		var cur []rune
		flush := func() {
			if len(cur) == 0 {
				return
			}
			w := string(cur)
			out[w] = true
			if prev != "" {
				out[prev+w] = true
			}
			prev, cur = w, cur[:0]
		}
		for _, r := range t {
			if r >= 0xFF01 && r <= 0xFF5E {
				r -= 0xFEE0
			}
			r = unicode.ToLower(r)
			switch {
			case isASCIIAlnum(r):
				cur = append(cur, r)
			case r > 0x7F && !unicode.IsSpace(r) && r != '・':
				// 日本語をはさんだら、となり合う2語としてはつなげない
				flush()
				prev = ""
			default:
				flush()
			}
		}
		flush()
	}
	return out
}

// restrictionOf は、分類から API の形を作る。asConfirm なら、block の分類を「確かめてから出品」として出す
// （Gemini の確かさが possible のとき。写真1枚で決めつけない）。
func restrictionOf(d RestrictionDef, asConfirm bool) Restriction {
	r := Restriction{Level: d.Level, Code: d.Code, Label: d.Label, Message: d.Reason, Ask: d.Ask}
	if d.Level == LevelBlock && asConfirm {
		r.Level = LevelConfirm
		r.Ask = "この商品が「" + d.Label + "」に当てはまらないことを確かめてください。"
	}
	return r
}

// severity は、きびしさの順。出品できない > 確かめが要る > 電池（止めない）> 制限なし。
func (r Restriction) severity() int {
	switch {
	case r.Level == LevelBlock:
		return 3
	case r.NeedsConfirmation():
		return 2
	case r.Level == LevelConfirm:
		return 1
	}
	return 0
}

// Decide は、Gemini の判定（分類と確かさ）と、言葉の照合の結果から、段階を決める。
//   - 言葉の一致は clear として扱う（block の言葉が見つかれば block）
//   - Gemini が block の分類を選んでも、確かさが clear でなければ confirm に下げる
//   - 複数あれば、いちばんきびしいもの（同じきびしさなら、言葉の一致を先に）
//
// 知らない分類・none は無視する。
func Decide(aiCode, aiCertainty string, hits []Hit) Restriction {
	best := NoRestriction
	consider := func(r Restriction) {
		if r.severity() > best.severity() {
			best = r
		}
	}
	for _, h := range hits {
		if d, ok := FindRestriction(h.Code); ok {
			consider(restrictionOf(d, false))
		}
	}
	if d, ok := FindRestriction(RestrictionCode(strings.TrimSpace(aiCode))); ok && !d.TextOnly {
		consider(restrictionOf(d, aiCertainty != CertaintyClear))
	}
	return best
}

// DecideIntent は、探しものの判定。block だけを使う（confirm の段階は使わない）。出品だけに使う分類は見ない。
func DecideIntent(aiCode, aiCertainty string, hits []Hit) Restriction {
	var kept []Hit
	for _, h := range hits {
		if d, ok := FindRestriction(h.Code); ok && !d.ListingOnly {
			kept = append(kept, h)
		}
	}
	if d, ok := FindRestriction(RestrictionCode(strings.TrimSpace(aiCode))); ok && d.ListingOnly {
		aiCode = string(CodeNone)
	}
	if r := Decide(aiCode, aiCertainty, kept); r.Blocked() {
		return r
	}
	return NoRestriction
}

// PSEMarkKey は、電池を内蔵する製品に足す項目（PSE マーク）。未確認の項目として扱い、型番ラベルの写真をお願いする。
const PSEMarkKey = "pse_mark"

// HasBattery は、電池を内蔵する製品か（Gemini の判定か、言葉の照合のどちらかで）。
// ほかの分類のほうがきびしくても、電池なら PSE マークを未確認の項目として扱う。
func HasBattery(aiCode string, hits []Hit) bool {
	if RestrictionCode(strings.TrimSpace(aiCode)) == CodeBattery {
		return true
	}
	for _, h := range hits {
		if h.Code == CodeBattery {
			return true
		}
	}
	return false
}

// WithPSEMark は、電池を内蔵する製品の項目に PSE マークを足す。
// 出品者が入力した値（given の中の pse_mark）があればそれを確認済みとして、なければ未確認として入れる。
// すでに入っていれば何もしない。
func WithPSEMark(attrs, given []Attribute) []Attribute {
	for _, a := range attrs {
		if a.Key == PSEMarkKey {
			return attrs
		}
	}
	pse := Attribute{Key: PSEMarkKey, Status: StatusUnknown}
	for _, a := range given {
		if a.Key != PSEMarkKey || a.Value == nil || a.Source == nil {
			continue
		}
		if v := truncate(trimSpace(*a.Value), maxAttrValueLength); v != "" {
			src := SourceUser
			pse = Attribute{Key: PSEMarkKey, Value: &v, Status: StatusUserConfirmed, Source: &src}
		}
	}
	return append(attrs, pse)
}

// PSEPhotoHint は、PSE マークが未確認のときの撮影の案内。
const PSEPhotoHint = "PSE マークのある型番ラベルを撮影してください"

// 出品禁止物のルールで受け付けられないときのエラー（422）。本文に restriction を足して返す。
var (
	ErrProhibitedItem     = NewError(KindUnprocessable, "prohibited_item", "この商品は出品できません")
	ErrRestrictionConfirm = NewError(KindUnprocessable, "restriction_confirm_required", "出品の前に確かめてください")
	ErrProhibitedIntent   = NewError(KindUnprocessable, "prohibited_intent", "この探しものは登録できません")
	restrictionErrorField = "restriction"
)

// RestrictionError は、判定の結果を本文（restriction）に入れたエラーを作る。
func RestrictionError(base *Error, r Restriction) *Error {
	return base.With(restrictionErrorField, r)
}
