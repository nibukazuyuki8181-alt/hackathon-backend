# デモ用の相手役データ（seed_demo.json）を作る。分類ごとに、出品（安めの品・定番の品）と「なんでも」の探しものを置く。
# 使い方: python3 scripts/gen_seed_demo.py internal/usecase/seed_demo.json
# 出品の写真は scripts/seed_images.json（分類・商品名 → 保存先の名前）から付ける。写真そのものは Cloud Storage の seed/items/ に置いてある
# （scripts/gen_seed_images.py で作る）。ここに載っていない出品は、写真なしになる。
import json, os, sys
IMG = {(e['category'], e['name'], e.get('nth', 1)): e['image'] for e in json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'seed_images.json')))}
E='家電・スマホ・カメラ > '; G='ゲーム・おもちゃ > '; B='本・音楽・映像 > '; F='ファッション > '; C='コスメ・美容'; I='インテリア・生活 > '; S='スポーツ・アウトドア > '
# (分類, [(商品名, 状態, これ以上なら売る, 進め方, {項目})], (探しものの文章, まとめ, これ以下なら買う))
D = [
 (E+'スマホ・タブレット > スマートフォン', [
   ('iPhone 13 128GB', 'good', 38000, 'balanced', {'brand':'Apple','model':'iPhone 13','storage_gb':'128'}),
   ('iPhone 12 64GB', 'fair', 22000, 'quick', {'brand':'Apple','model':'iPhone 12','storage_gb':'64'}),
   ('iPhone SE（第2世代）64GB', 'fair', 9000, 'quick', {'brand':'Apple','model':'iPhone SE 第2世代','storage_gb':'64'}),
   ('Google Pixel 7a 128GB', 'good', 25000, 'balanced', {'brand':'Google','model':'Pixel 7a','storage_gb':'128'}),
   ('Galaxy S22 256GB', 'good', 30000, 'balanced', {'brand':'Samsung','model':'Galaxy S22','storage_gb':'256'}),
   ('AQUOS sense7 128GB', 'good', 12000, 'quick', {'brand':'SHARP','model':'AQUOS sense7','storage_gb':'128'}),
  ], ('スマートフォンならなんでも。動けば多少の傷は気にしない', 'スマートフォン', 70000)),
 (E+'スマホ・タブレット > タブレット', [
   ('iPad（第9世代）64GB', 'good', 22000, 'balanced', {'brand':'Apple','model':'iPad 第9世代','storage_gb':'64'}),
   ('iPad Air（第4世代）64GB', 'fair', 30000, 'balanced', {'brand':'Apple','model':'iPad Air 第4世代','storage_gb':'64'}),
   ('Fire HD 10 32GB', 'good', 5000, 'quick', {'brand':'Amazon','model':'Fire HD 10','storage_gb':'32'}),
  ], ('タブレットならなんでも', 'タブレット', 60000)),
 (E+'スマホ・タブレット > スマートウォッチ', [
   ('Apple Watch SE 40mm', 'good', 12000, 'balanced', {'brand':'Apple','model':'Apple Watch SE'}),
   ('Xiaomi Smart Band 8', 'like_new', 2500, 'quick', {'brand':'Xiaomi','model':'Smart Band 8'}),
  ], ('スマートウォッチかスマートバンド', 'スマートウォッチ', 30000)),
 (E+'スマホ周辺機器・充電器 > 充電器', [
   ('Anker Nano II 65W', 'good', 3000, 'balanced', {'brand':'Anker','model':'Nano II 65W','max_output_w':'65','ports':'USB-C×1'}),
   ('Anker 735 Charger 65W', 'like_new', 3500, 'balanced', {'brand':'Anker','model':'735 Charger','max_output_w':'65','ports':'USB-C×2・USB-A×1'}),
   ('Apple 20W USB-C電源アダプタ', 'good', 1000, 'quick', {'brand':'Apple','model':'20W USB-C','max_output_w':'20','ports':'USB-C×1'}),
   ('UGREEN 100W 4ポート充電器', 'good', 4000, 'balanced', {'brand':'UGREEN','model':'Nexode 100W','max_output_w':'100','ports':'USB-C×3・USB-A×1'}),
   ('CIO 30W 小型充電器', 'good', 1200, 'quick', {'brand':'CIO','model':'NovaPort SOLO 30W','max_output_w':'30','ports':'USB-C×1'}),
   ('Apple 96W USB-C電源アダプタ', 'fair', 3500, 'quick', {'brand':'Apple','model':'96W USB-C','max_output_w':'96','ports':'USB-C×1'}),
  ], ('充電器ならなんでも', '充電器', 8000)),
 (E+'スマホ周辺機器・充電器 > モバイルバッテリー', [
   ('Anker PowerCore 10000', 'good', 1500, 'quick', {'brand':'Anker','model':'PowerCore 10000','capacity_mah':'10000','max_output_w':'12','ports':'USB-A×1'}),
   ('Anker 733 Power Bank', 'good', 3500, 'balanced', {'brand':'Anker','model':'733 Power Bank','capacity_mah':'10000','max_output_w':'65','ports':'USB-C×2・USB-A×1'}),
   ('Anker 737 Power Bank 24000mAh', 'like_new', 7000, 'balanced', {'brand':'Anker','model':'737 Power Bank','capacity_mah':'24000','max_output_w':'140','ports':'USB-C×2・USB-A×1'}),
   ('CIO SMARTCOBY Pro 10000mAh', 'good', 2500, 'quick', {'brand':'CIO','model':'SMARTCOBY Pro','capacity_mah':'10000','max_output_w':'35','ports':'USB-C×2・USB-A×1'}),
   ('エレコム モバイルバッテリー 5000mAh', 'fair', 600, 'quick', {'brand':'ELECOM','capacity_mah':'5000','max_output_w':'12','ports':'USB-A×1'}),
  ], ('モバイルバッテリーならなんでも', 'モバイルバッテリー', 9000)),
 (E+'スマホ周辺機器・充電器 > ケーブル・アダプタ', [
   ('USB-C to USB-C ケーブル 1m（100W）', 'like_new', 500, 'quick', {'brand':'Anker','ports':'USB-C to USB-C'}),
   ('Lightning ケーブル 1m', 'good', 400, 'quick', {'brand':'Apple','ports':'USB-C to Lightning'}),
   ('USB-C ハブ 7in1', 'good', 1800, 'balanced', {'brand':'UGREEN','model':'7in1 ハブ','ports':'HDMI・USB-A×3・SD・USB-C PD'}),
  ], ('ケーブルや変換アダプタ', 'ケーブル・アダプタ', 3000)),
 (E+'スマホ周辺機器・充電器 > スマホケース・保護フィルム', [
   ('iPhone 13 用 クリアケース', 'like_new', 400, 'quick', {'model':'iPhone 13 用','color':'透明'}),
   ('iPhone 14 用 手帳型ケース', 'good', 600, 'quick', {'model':'iPhone 14 用','color':'黒'}),
  ], ('スマホケース', 'スマホケース', 2000)),
 (E+'オーディオ > イヤホン', [
   ('AirPods Pro（第2世代）', 'good', 15000, 'balanced', {'brand':'Apple','model':'AirPods Pro 第2世代','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('AirPods（第3世代）', 'good', 9000, 'balanced', {'brand':'Apple','model':'AirPods 第3世代','connection':'Bluetooth','noise_cancelling':'なし'}),
   ('Sony WF-1000XM4', 'good', 9000, 'balanced', {'brand':'Sony','model':'WF-1000XM4','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('Anker Soundcore Liberty 4 NC', 'like_new', 5000, 'quick', {'brand':'Anker','model':'Liberty 4 NC','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('JBL Tune Flex', 'good', 3000, 'quick', {'brand':'JBL','model':'Tune Flex','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('有線イヤホン Shure SE215', 'good', 4000, 'balanced', {'brand':'Shure','model':'SE215','connection':'有線（3.5mm）','noise_cancelling':'なし'}),
  ], ('イヤホンならなんでも', 'イヤホン', 30000)),
 (E+'オーディオ > ヘッドホン', [
   ('Sony WH-1000XM4', 'good', 15000, 'balanced', {'brand':'Sony','model':'WH-1000XM4','connection':'Bluetooth・有線','noise_cancelling':'あり'}),
   ('Bose QuietComfort 45', 'good', 15000, 'balanced', {'brand':'Bose','model':'QuietComfort 45','connection':'Bluetooth・有線','noise_cancelling':'あり'}),
   ('audio-technica ATH-M50x', 'fair', 8000, 'balanced', {'brand':'audio-technica','model':'ATH-M50x','connection':'有線','noise_cancelling':'なし'}),
   ('Anker Soundcore Life Q30', 'good', 3500, 'quick', {'brand':'Anker','model':'Life Q30','connection':'Bluetooth','noise_cancelling':'あり'}),
  ], ('ヘッドホンならなんでも', 'ヘッドホン', 35000)),
 (E+'オーディオ > スピーカー', [
   ('JBL Flip 6', 'good', 7000, 'balanced', {'brand':'JBL','model':'Flip 6','connection':'Bluetooth'}),
   ('Anker Soundcore 2', 'good', 1800, 'quick', {'brand':'Anker','model':'Soundcore 2','connection':'Bluetooth'}),
   ('Echo Dot（第5世代）', 'like_new', 2500, 'quick', {'brand':'Amazon','model':'Echo Dot 第5世代','connection':'Wi-Fi・Bluetooth'}),
  ], ('スピーカーならなんでも', 'スピーカー', 20000)),
 (E+'カメラ > デジタル一眼', [
   ('Canon EOS Kiss X9 レンズキット', 'fair', 25000, 'balanced', {'brand':'Canon','model':'EOS Kiss X9','lens_included':'あり（18-55mm）','sensor_size':'APS-C'}),
   ('Nikon D5600 レンズキット', 'good', 30000, 'balanced', {'brand':'Nikon','model':'D5600','lens_included':'あり（18-55mm）','sensor_size':'APS-C'}),
  ], ('一眼レフ', 'デジタル一眼', 70000)),
 (E+'カメラ > ミラーレス一眼', [
   ('Sony α6400 レンズキット', 'good', 60000, 'balanced', {'brand':'Sony','model':'α6400','lens_included':'あり（16-50mm）','sensor_size':'APS-C'}),
   ('OLYMPUS PEN E-PL9 レンズキット', 'good', 25000, 'quick', {'brand':'OLYMPUS','model':'PEN E-PL9','lens_included':'あり（14-42mm）','sensor_size':'マイクロフォーサーズ'}),
   ('Canon EOS M200 ボディ', 'fair', 20000, 'quick', {'brand':'Canon','model':'EOS M200','lens_included':'なし','sensor_size':'APS-C'}),
  ], ('ミラーレス一眼', 'ミラーレス一眼', 100000)),
 (E+'カメラ > コンパクトデジタルカメラ', [
   ('Sony Cyber-shot RX100', 'good', 18000, 'balanced', {'brand':'Sony','model':'DSC-RX100','sensor_size':'1型'}),
   ('Canon IXY 650', 'fair', 6000, 'quick', {'brand':'Canon','model':'IXY 650','sensor_size':'1/2.3型'}),
  ], ('コンパクトなデジカメ', 'デジカメ', 50000)),
 (E+'カメラ > レンズ', [
   ('Canon EF 50mm F1.8 STM', 'good', 10000, 'balanced', {'brand':'Canon','model':'EF50mm F1.8 STM'}),
   ('Sony E 35mm F1.8 OSS', 'good', 25000, 'balanced', {'brand':'Sony','model':'SEL35F18'}),
  ], ('カメラのレンズ', 'レンズ', 60000)),
 (E+'カメラ > アクションカメラ', [
   ('GoPro HERO9 Black', 'good', 22000, 'balanced', {'brand':'GoPro','model':'HERO9 Black'}),
   ('DJI Osmo Pocket', 'fair', 12000, 'quick', {'brand':'DJI','model':'Osmo Pocket'}),
  ], ('アクションカメラ', 'アクションカメラ', 50000)),
 (E+'PC・周辺機器 > ノートPC', [
   ('MacBook Air M1 256GB', 'good', 60000, 'balanced', {'brand':'Apple','model':'MacBook Air M1','storage_gb':'256'}),
   ('MacBook Pro 13インチ 2020 512GB', 'fair', 60000, 'balanced', {'brand':'Apple','model':'MacBook Pro 13 2020','storage_gb':'512'}),
   ('Lenovo IdeaPad Slim 5 512GB', 'good', 40000, 'quick', {'brand':'Lenovo','model':'IdeaPad Slim 5','storage_gb':'512'}),
   ('Chromebook 14インチ 64GB', 'fair', 10000, 'quick', {'brand':'ASUS','model':'Chromebook C425','storage_gb':'64'}),
  ], ('ノートパソコン。授業で使えればいい', 'ノートPC', 120000)),
 (E+'PC・周辺機器 > デスクトップPC', [
   ('Mac mini M1 256GB', 'good', 45000, 'balanced', {'brand':'Apple','model':'Mac mini M1','storage_gb':'256'}),
   ('デスクトップPC Core i5 SSD 512GB', 'fair', 25000, 'quick', {'brand':'DELL','model':'OptiPlex 3080','storage_gb':'512'}),
  ], ('デスクトップパソコン', 'デスクトップPC', 120000)),
 (E+'PC・周辺機器 > モニター', [
   ('Dell 24インチ モニター', 'good', 8000, 'quick', {'brand':'Dell','model':'S2421HS','dimensions':'24インチ'}),
   ('LG 27インチ 4Kモニター', 'good', 18000, 'balanced', {'brand':'LG','model':'27UL500','dimensions':'27インチ'}),
  ], ('PCモニター', 'モニター', 40000)),
 (E+'PC・周辺機器 > キーボード', [
   ('Logicool K380', 'like_new', 2000, 'quick', {'brand':'Logicool','model':'K380','connection':'Bluetooth'}),
   ('Apple Magic Keyboard', 'good', 5000, 'balanced', {'brand':'Apple','model':'Magic Keyboard','connection':'Bluetooth'}),
   ('HHKB Professional HYBRID Type-S', 'good', 20000, 'firm', {'brand':'PFU','model':'HHKB HYBRID Type-S','connection':'Bluetooth・USB'}),
   ('Logicool MX Keys', 'good', 7000, 'balanced', {'brand':'Logicool','model':'MX Keys','connection':'Bluetooth・USBレシーバー'}),
  ], ('キーボードならなんでも', 'キーボード', 30000)),
 (E+'PC・周辺機器 > マウス', [
   ('Logicool MX Master 3', 'good', 5000, 'balanced', {'brand':'Logicool','model':'MX Master 3','connection':'Bluetooth・USBレシーバー'}),
   ('Logicool M650 ワイヤレスマウス', 'like_new', 1500, 'quick', {'brand':'Logicool','model':'M650','connection':'Bluetooth・USBレシーバー'}),
   ('Apple Magic Mouse', 'good', 4000, 'balanced', {'brand':'Apple','model':'Magic Mouse','connection':'Bluetooth'}),
   ('エレコム 有線マウス', 'good', 300, 'quick', {'brand':'ELECOM','connection':'有線（USB）'}),
  ], ('マウスならなんでも', 'マウス', 12000)),
 (E+'PC・周辺機器 > その他の周辺機器', [
   ('Webカメラ Logicool C920', 'good', 3500, 'balanced', {'brand':'Logicool','model':'C920','connection':'USB','device_type':'Webカメラ'}),
   ('外付けSSD 1TB', 'good', 6000, 'balanced', {'brand':'SanDisk','model':'Extreme Portable SSD','connection':'USB-C','device_type':'外付けSSD'}),
   ('ノートPCスタンド', 'good', 1200, 'quick', {'brand':'BoYata','device_type':'PCスタンド'}),
  ], ('PCの周辺機器', 'PC周辺機器', 20000)),
 (E+'生活家電 > キッチン家電', [
   ('象印 電気ケトル 1.0L', 'good', 1500, 'quick', {'brand':'象印','model':'CK-DA10'}),
   ('BALMUDA The Toaster', 'good', 12000, 'balanced', {'brand':'BALMUDA','model':'K05A'}),
   ('ティファール 電気ケトル 0.8L', 'fair', 800, 'quick', {'brand':'T-fal','model':'アプレシア'}),
  ], ('キッチン家電', 'キッチン家電', 25000)),
 (E+'生活家電 > 掃除機', [
   ('Dyson V8 Slim', 'good', 15000, 'balanced', {'brand':'Dyson','model':'V8 Slim'}),
   ('マキタ 充電式クリーナー', 'good', 5000, 'quick', {'brand':'マキタ','model':'CL107FD'}),
  ], ('掃除機', '掃除機', 40000)),
 (E+'生活家電 > 美容家電', [
   ('Panasonic ナノケア ドライヤー', 'good', 8000, 'balanced', {'brand':'Panasonic','model':'EH-NA0G'}),
   ('ヘアアイロン 26mm', 'good', 1500, 'quick', {'brand':'SALONIA','model':'セラミック カールアイロン'}),
  ], ('ドライヤーやヘアアイロン', '美容家電', 25000)),
 (E+'生活家電 > 照明', [
   ('白のデスクライト', 'good', 1500, 'quick', {'brand':'山田照明','color':'白'}),
   ('Philips Hue スターターセット', 'good', 6000, 'balanced', {'brand':'Philips','model':'Hue','color':'白'}),
  ], ('デスクライトや照明', '照明', 10000)),
 (E+'生活家電 > その他の生活家電', [
   ('加湿器 3L', 'good', 2000, 'quick', {'brand':'山善','model':'KSF-K28'}),
   ('サーキュレーター', 'good', 2500, 'quick', {'brand':'アイリスオーヤマ','model':'PCF-SC15'}),
  ], ('生活家電', '生活家電', 20000)),
 (G+'ゲーム > ゲーム機本体', [
   ('Nintendo Switch（有機ELモデル）', 'good', 26000, 'balanced', {'brand':'Nintendo','model':'Switch 有機ELモデル','storage_gb':'64'}),
   ('Nintendo Switch Lite', 'good', 12000, 'quick', {'brand':'Nintendo','model':'Switch Lite','storage_gb':'32'}),
   ('PlayStation 5', 'good', 45000, 'balanced', {'brand':'Sony','model':'PlayStation 5','storage_gb':'825'}),
   ('PlayStation 4 500GB', 'fair', 12000, 'quick', {'brand':'Sony','model':'PlayStation 4','storage_gb':'500'}),
  ], ('ゲーム機ならなんでも', 'ゲーム機', 60000)),
 (G+'ゲーム > ゲームソフト', [
   ('マリオカート8 デラックス', 'good', 3500, 'quick', {'platform':'Nintendo Switch'}),
   ('あつまれ どうぶつの森', 'good', 3000, 'quick', {'platform':'Nintendo Switch'}),
   ('ゼルダの伝説 ティアーズ オブ ザ キングダム', 'good', 4500, 'balanced', {'platform':'Nintendo Switch'}),
   ('エルデンリング', 'good', 2500, 'quick', {'platform':'PlayStation 5'}),
   ('スプラトゥーン3', 'good', 3500, 'quick', {'platform':'Nintendo Switch'}),
  ], ('ゲームソフト', 'ゲームソフト', 8000)),
 (G+'ゲーム > コントローラー・周辺機器', [
   ('Nintendo Switch Proコントローラー', 'good', 4000, 'balanced', {'brand':'Nintendo','platform':'Nintendo Switch','connection':'Bluetooth'}),
   ('DualSense ワイヤレスコントローラー', 'good', 4500, 'balanced', {'brand':'Sony','platform':'PlayStation 5','connection':'Bluetooth・USB'}),
   ('Joy-Con（L）/（R）', 'fair', 3000, 'quick', {'brand':'Nintendo','platform':'Nintendo Switch','connection':'Bluetooth'}),
  ], ('ゲームのコントローラー', 'コントローラー', 10000)),
 (G+'おもちゃ > フィギュア', [
   ('ねんどろいど', 'like_new', 2500, 'quick', {'brand':'グッドスマイルカンパニー'}),
   ('一番くじ フィギュア', 'new', 1500, 'quick', {'brand':'BANDAI SPIRITS'}),
  ], ('フィギュア', 'フィギュア', 10000)),
 (G+'おもちゃ > プラモデル', [
   ('ガンプラ HG 未組立', 'new', 1200, 'quick', {'brand':'BANDAI','age':'8歳以上'}),
   ('ガンプラ RG 未組立', 'new', 2500, 'balanced', {'brand':'BANDAI','age':'15歳以上'}),
  ], ('プラモデル', 'プラモデル', 8000)),
 (G+'おもちゃ > ぬいぐるみ', [
   ('ポケモン ピカチュウ ぬいぐるみ', 'good', 800, 'quick', {'brand':'ポケモンセンター'}),
   ('すみっコぐらし ぬいぐるみ', 'like_new', 600, 'quick', {'brand':'サンエックス'}),
  ], ('ぬいぐるみ', 'ぬいぐるみ', 5000)),
 (G+'おもちゃ > ボードゲーム・カードゲーム', [
   ('カタン スタンダード', 'good', 2500, 'quick', {'brand':'ジーピー','age':'10歳以上'}),
   ('ドブル', 'good', 1000, 'quick', {'brand':'ホビージャパン','age':'6歳以上'}),
  ], ('ボードゲームやカードゲーム', 'ボードゲーム', 8000)),
 (G+'おもちゃ > その他のおもちゃ', [
   ('ルービックキューブ', 'good', 500, 'quick', {'brand':'メガハウス','age':'6歳以上'}),
   ('レゴ クラシック', 'good', 2000, 'quick', {'brand':'LEGO','age':'4歳以上'}),
  ], ('おもちゃ', 'おもちゃ', 8000)),
 (B+'本 > 小説', [
   ('コンビニ人間', 'good', 300, 'quick', {'author':'村田沙耶香'}),
   ('かがみの孤城', 'good', 500, 'quick', {'author':'辻村深月'}),
   ('ノルウェイの森 上下セット', 'fair', 400, 'quick', {'author':'村上春樹'}),
  ], ('小説ならなんでも', '小説', 2000)),
 (B+'本 > 漫画', [
   ('ONE PIECE 1〜30巻セット', 'fair', 3000, 'quick', {'author':'尾田栄一郎'}),
   ('SPY×FAMILY 1〜10巻', 'good', 2500, 'quick', {'author':'遠藤達哉'}),
   ('葬送のフリーレン 1〜11巻', 'good', 3500, 'balanced', {'author':'山田鐘人・アベツカサ'}),
  ], ('漫画', '漫画', 10000)),
 (B+'本 > 実用書・ビジネス書', [
   ('7つの習慣', 'good', 800, 'quick', {'author':'スティーブン・R・コヴィー'}),
   ('リーダブルコード', 'good', 1200, 'quick', {'author':'Dustin Boswell・Trevor Foucher'}),
  ], ('ビジネス書や実用書', '実用書', 3000)),
 (B+'本 > 参考書・教科書', [
   ('線形代数入門', 'fair', 1000, 'quick', {'author':'齋藤正彦'}),
   ('解析入門 I', 'fair', 1200, 'quick', {'author':'杉浦光夫'}),
   ('TOEIC 公式問題集 9', 'good', 1500, 'quick', {'author':'ETS'}),
  ], ('大学の教科書や参考書', '教科書', 5000)),
 (B+'本 > 絵本・児童書', [
   ('はらぺこあおむし', 'good', 400, 'quick', {'author':'エリック・カール'}),
   ('ぐりとぐら', 'good', 300, 'quick', {'author':'中川李枝子'}),
  ], ('絵本', '絵本', 2000)),
 (B+'本 > 雑誌', [
   ('BRUTUS 最新号', 'good', 300, 'quick', {}),
   ('Number 最新号', 'good', 300, 'quick', {}),
  ], ('雑誌', '雑誌', 1500)),
 (B+'音楽 > CD', [
   ('ベストアルバム CD', 'good', 500, 'quick', {'author':'Mr.Children'}),
   ('アルバム CD', 'good', 600, 'quick', {'author':'YOASOBI'}),
  ], ('CD', 'CD', 3000)),
 (B+'音楽 > レコード', [
   ('LPレコード', 'good', 1500, 'quick', {'author':'山下達郎'}),
   ('LPレコード', 'fair', 1000, 'quick', {'author':'The Beatles'}),
  ], ('レコード', 'レコード', 8000)),
 (B+'音楽 > 楽器', [
   ('YAMAHA アコースティックギター', 'good', 8000, 'balanced', {'brand':'YAMAHA','model':'FG800'}),
   ('CASIO 電子キーボード 61鍵', 'good', 5000, 'quick', {'brand':'CASIO','model':'CT-S200'}),
   ('ウクレレ', 'good', 2500, 'quick', {'brand':'Famous','model':'FS-1'}),
  ], ('楽器', '楽器', 40000)),
 (B+'映像 > DVD', [
   ('ジブリ DVD', 'good', 1500, 'quick', {}),
   ('映画 DVD', 'good', 500, 'quick', {}),
  ], ('DVD', 'DVD', 4000)),
 (B+'映像 > ブルーレイ', [
   ('映画 ブルーレイ', 'good', 800, 'quick', {}),
   ('アニメ ブルーレイ BOX', 'good', 5000, 'balanced', {}),
  ], ('ブルーレイ', 'ブルーレイ', 10000)),
]
def wear(path, names, budget, extra=None):
    items=[]
    for n,brand,size,color,material,cond,price in names:
        a={'brand':brand,'size':size,'color':color,'material':material}
        if extra: a.update(extra)
        items.append((n,cond,price,'quick' if price<3000 else 'balanced',{k:v for k,v in a.items() if v}))
    return items
D += [
 (F+'メンズ服 > トップス', wear('', [('ユニクロ オックスフォードシャツ','UNIQLO','M','白','綿','good',800),('ノースフェイス ロゴTシャツ','THE NORTH FACE','L','黒','綿','good',1500),('無印良品 ニット','無印良品','M','グレー','ウール','fair',700)], 0), ('メンズのトップス', 'メンズのトップス', 8000)),
 (F+'メンズ服 > アウター', wear('', [('ノースフェイス マウンテンライトジャケット','THE NORTH FACE','M','黒','ナイロン','good',18000),('ユニクロ ダウンジャケット','UNIQLO','L','紺','ナイロン','fair',2000)], 0), ('メンズのアウター', 'メンズのアウター', 40000)),
 (F+'メンズ服 > パンツ', wear('', [('リーバイス 501','Levi\'s','W32','青','デニム','good',2500),('ユニクロ スマートアンクルパンツ','UNIQLO','M','黒','ポリエステル','good',800)], 0), ('メンズのパンツ', 'メンズのパンツ', 10000)),
 (F+'メンズ服 > スーツ', wear('', [('スーツ 上下セット','THE SUIT COMPANY','AB5','紺','ウール','good',5000),('就活用スーツ','AOKI','A6','黒','ウール','fair',3000)], 0), ('スーツ', 'スーツ', 20000)),
 (F+'メンズ服 > その他のメンズ服', wear('', [('ルームウェア 上下','GU','L','グレー','綿','good',600),('ネクタイ','ポール・スミス','','紺','シルク','good',1200)], 0), ('メンズの服', 'メンズの服', 8000)),
 (F+'レディース服 > トップス', wear('', [('ブラウス','ZARA','M','白','ポリエステル','good',800),('ニットカーディガン','UNIQLO','M','ベージュ','ウール','good',900)], 0), ('レディースのトップス', 'レディースのトップス', 8000)),
 (F+'レディース服 > アウター', wear('', [('トレンチコート','BEAMS','M','ベージュ','綿','good',5000),('ダウンコート','UNIQLO','S','黒','ナイロン','fair',2000)], 0), ('レディースのアウター', 'レディースのアウター', 30000)),
 (F+'レディース服 > ワンピース', wear('', [('ロングワンピース','SNIDEL','F','黒','ポリエステル','good',3000),('シャツワンピース','GU','M','青','綿','good',800)], 0), ('ワンピース', 'ワンピース', 15000)),
 (F+'レディース服 > スカート', wear('', [('プリーツスカート','UNIQLO','M','グレー','ポリエステル','good',700),('デニムスカート','moussy','S','青','デニム','good',1500)], 0), ('スカート', 'スカート', 8000)),
 (F+'レディース服 > パンツ', wear('', [('ワイドパンツ','GU','M','黒','ポリエステル','good',700),('デニムパンツ','Levi\'s','W26','青','デニム','fair',1500)], 0), ('レディースのパンツ', 'レディースのパンツ', 8000)),
 (F+'レディース服 > その他のレディース服', wear('', [('パジャマ 上下','ジェラートピケ','F','ピンク','綿','good',1500),('スカーフ','','','柄','シルク','good',800)], 0), ('レディースの服', 'レディースの服', 8000)),
 (F+'靴 > スニーカー', wear('', [('ナイキ エアフォース1','NIKE','27cm','白','レザー','good',5000),('ニューバランス 996','New Balance','26cm','グレー','スエード','good',4000),('コンバース オールスター','CONVERSE','25cm','黒','キャンバス','fair',1200),('アディダス スタンスミス','adidas','24.5cm','白','レザー','good',3000)], 0), ('スニーカーならなんでも', 'スニーカー', 15000)),
 (F+'靴 > 革靴', wear('', [('リーガル ストレートチップ','REGAL','26cm','黒','牛革','good',6000),('ドクターマーチン 3ホール','Dr.Martens','UK7','黒','レザー','good',8000)], 0), ('革靴', '革靴', 25000)),
 (F+'靴 > ブーツ', wear('', [('ショートブーツ','UGG','24cm','茶','スエード','good',5000),('レインブーツ','HUNTER','UK5','黒','ラバー','good',4000)], 0), ('ブーツ', 'ブーツ', 20000)),
 (F+'靴 > サンダル', wear('', [('ビルケンシュトック アリゾナ','BIRKENSTOCK','26cm','茶','レザー','good',4000),('テバ ハリケーン','Teva','25cm','黒','ナイロン','good',2500)], 0), ('サンダル', 'サンダル', 12000)),
 (F+'靴 > その他の靴', wear('', [('スリッポン','VANS','26cm','黒','キャンバス','good',1500),('ルームシューズ','無印良品','M','グレー','綿','good',400)], 0), ('靴', '靴', 10000)),
 (F+'バッグ > リュック', [
   ('黒のリュック 25L', 'good', 2500, 'balanced', {'capacity_l':'25','color':'黒','material':'ナイロン'}),
   ('ノースフェイス ヒューズボックス 30L', 'good', 6000, 'balanced', {'brand':'THE NORTH FACE','capacity_l':'30','color':'黒','material':'ポリエステル'}),
   ('アネロ リュック', 'fair', 1000, 'quick', {'brand':'anello','capacity_l':'15','color':'紺','material':'ポリエステル'}),
  ], ('リュックならなんでも', 'リュック', 15000)),
 (F+'バッグ > ショルダーバッグ', [
   ('革のショルダーバッグ', 'fair', 2000, 'quick', {'color':'茶','material':'牛革'}),
   ('ポーター ショルダーバッグ', 'good', 5000, 'balanced', {'brand':'PORTER','color':'黒','material':'ナイロン'}),
  ], ('ショルダーバッグ', 'ショルダーバッグ', 15000)),
 (F+'バッグ > トートバッグ', [
   ('L.L.Bean トートバッグ', 'good', 2000, 'quick', {'brand':'L.L.Bean','color':'生成り','material':'キャンバス'}),
   ('無印良品 トートバッグ', 'good', 400, 'quick', {'brand':'無印良品','color':'黒','material':'ナイロン'}),
  ], ('トートバッグ', 'トートバッグ', 8000)),
 (F+'バッグ > ハンドバッグ', [
   ('コーチ ハンドバッグ', 'good', 8000, 'balanced', {'brand':'COACH','color':'黒','material':'レザー'}),
   ('ハンドバッグ', 'good', 1500, 'quick', {'color':'ベージュ','material':'合成皮革'}),
  ], ('ハンドバッグ', 'ハンドバッグ', 20000)),
 (F+'バッグ > その他のバッグ', [
   ('ボストンバッグ', 'good', 2000, 'quick', {'color':'紺','material':'ナイロン','capacity_l':'40'}),
   ('サコッシュ', 'good', 500, 'quick', {'color':'黒','material':'ナイロン'}),
  ], ('バッグ', 'バッグ', 10000)),
 (F+'財布・小物 > 財布', [
   ('ポーター 二つ折り財布', 'good', 4000, 'balanced', {'brand':'PORTER','color':'黒','material':'牛革'}),
   ('長財布', 'fair', 800, 'quick', {'color':'茶','material':'合成皮革'}),
  ], ('財布', '財布', 15000)),
 (F+'財布・小物 > 帽子', [
   ('ニューエラ キャップ', 'good', 1500, 'quick', {'brand':'NEW ERA','color':'黒','size':'フリー'}),
   ('バケットハット', 'good', 800, 'quick', {'color':'ベージュ','size':'M'}),
  ], ('帽子', '帽子', 6000)),
 (F+'財布・小物 > ベルト', [
   ('レザーベルト', 'good', 1000, 'quick', {'color':'黒','material':'牛革'}),
   ('ガチャベルト', 'good', 400, 'quick', {'color':'カーキ','material':'ナイロン'}),
  ], ('ベルト', 'ベルト', 5000)),
 (F+'財布・小物 > その他の小物', [
   ('キーケース', 'good', 1000, 'quick', {'color':'茶','material':'牛革'}),
   ('マフラー', 'good', 1000, 'quick', {'color':'グレー','material':'ウール'}),
  ], ('ファッション小物', '小物', 6000)),
 (F+'時計・アクセサリー > 腕時計', [
   ('CASIO チープカシオ', 'good', 800, 'quick', {'brand':'CASIO','model':'A158WA','material':'ステンレス'}),
   ('G-SHOCK DW-5600', 'good', 5000, 'balanced', {'brand':'CASIO','model':'DW-5600','material':'樹脂'}),
   ('SEIKO 5 自動巻き', 'good', 12000, 'balanced', {'brand':'SEIKO','model':'SRPD','material':'ステンレス'}),
  ], ('腕時計', '腕時計', 30000)),
 (F+'時計・アクセサリー > アクセサリー', [
   ('シルバーネックレス', 'good', 1500, 'quick', {'material':'シルバー925'}),
   ('ピアス', 'like_new', 800, 'quick', {'material':'ゴールド'}),
  ], ('アクセサリー', 'アクセサリー', 8000)),
 (C+' > スキンケア', [
   ('化粧水 未開封', 'new', 800, 'quick', {'brand':'無印良品'}),
   ('美容液 未開封', 'new', 2500, 'quick', {'brand':'SK-II'}),
  ], ('スキンケア用品', 'スキンケア', 6000)),
 (C+' > メイク', [
   ('リップ 未使用', 'new', 1000, 'quick', {'brand':'CHANEL','color':'ピンク'}),
   ('アイシャドウパレット', 'like_new', 1500, 'quick', {'brand':'Dior','color':'ブラウン'}),
  ], ('メイク用品', 'メイク', 6000)),
 (C+' > 香水', [
   ('香水 50ml', 'like_new', 3000, 'balanced', {'brand':'Jo Malone'}),
   ('香水 30ml', 'good', 1500, 'quick', {'brand':'SHIRO'}),
  ], ('香水', '香水', 12000)),
 (C+' > ヘアケア', [
   ('シャンプー＆トリートメント 未開封', 'new', 1200, 'quick', {'brand':'BOTANIST'}),
   ('ヘアオイル', 'like_new', 800, 'quick', {'brand':'ミルボン'}),
  ], ('ヘアケア用品', 'ヘアケア', 5000)),
 (I+'家具 > 机・テーブル', [
   ('IKEA デスク 120cm', 'good', 3000, 'quick', {'brand':'IKEA','dimensions':'幅120×奥行60cm','color':'白','material':'パーティクルボード'}),
   ('ローテーブル', 'good', 1500, 'quick', {'dimensions':'幅80×奥行50cm','color':'ナチュラル','material':'木'}),
  ], ('机かテーブル', '机・テーブル', 15000)),
 (I+'家具 > 椅子', [
   ('オフィスチェア', 'good', 5000, 'balanced', {'brand':'オカムラ','color':'黒','material':'メッシュ'}),
   ('ダイニングチェア', 'good', 1500, 'quick', {'color':'ナチュラル','material':'木'}),
  ], ('椅子', '椅子', 20000)),
 (I+'家具 > 収納', [
   ('カラーボックス 3段', 'good', 500, 'quick', {'brand':'ニトリ','dimensions':'幅42×高さ88cm','color':'白'}),
   ('IKEA KALLAX シェルフ', 'good', 3000, 'quick', {'brand':'IKEA','dimensions':'77×77cm','color':'白'}),
  ], ('収納家具', '収納', 10000)),
 (I+'家具 > ベッド・寝具', [
   ('掛け布団 シングル', 'good', 1500, 'quick', {'brand':'ニトリ','dimensions':'シングル','color':'白','material':'ポリエステル'}),
   ('マットレス シングル', 'good', 4000, 'quick', {'brand':'無印良品','dimensions':'シングル'}),
  ], ('寝具', '寝具', 15000)),
 (I+'家具 > その他の家具', [
   ('姿見ミラー', 'good', 1500, 'quick', {'dimensions':'高さ150cm','color':'白'}),
   ('ハンガーラック', 'good', 1000, 'quick', {'color':'黒','material':'スチール'}),
  ], ('家具', '家具', 10000)),
 (I+'キッチン・食器 > 食器', [
   ('イッタラ ティーマ プレート', 'good', 1200, 'quick', {'brand':'iittala','material':'陶器'}),
   ('マグカップ 2個セット', 'good', 500, 'quick', {'material':'陶器'}),
  ], ('食器', '食器', 5000)),
 (I+'キッチン・食器 > 調理器具', [
   ('ティファール フライパンセット', 'good', 2500, 'quick', {'brand':'T-fal','material':'アルミ'}),
   ('ル・クルーゼ 鍋 20cm', 'good', 9000, 'balanced', {'brand':'LE CREUSET','material':'鋳物'}),
  ], ('調理器具', '調理器具', 15000)),
 (I+'キッチン・食器 > その他のキッチン用品', [
   ('保存容器セット', 'like_new', 500, 'quick', {'material':'ガラス'}),
   ('水筒 500ml', 'good', 800, 'quick', {'brand':'サーモス','material':'ステンレス'}),
  ], ('キッチン用品', 'キッチン用品', 4000)),
 (I+'日用品・雑貨 > 文房具', [
   ('LAMY サファリ 万年筆', 'good', 1500, 'quick', {'brand':'LAMY','color':'黒'}),
   ('ジェットストリーム 4&1', 'good', 400, 'quick', {'brand':'uni','color':'黒'}),
  ], ('文房具', '文房具', 4000)),
 (I+'日用品・雑貨 > インテリア雑貨', [
   ('アロマディフューザー', 'good', 1200, 'quick', {'brand':'無印良品','color':'白'}),
   ('観葉植物の鉢', 'good', 600, 'quick', {'color':'白'}),
  ], ('インテリア雑貨', 'インテリア雑貨', 5000)),
 (I+'日用品・雑貨 > その他の日用品', [
   ('折りたたみ傘', 'good', 600, 'quick', {'brand':'Wpc.','color':'紺'}),
   ('タオルセット', 'new', 500, 'quick', {'brand':'今治タオル','color':'白'}),
  ], ('日用品', '日用品', 4000)),
 (S+'スポーツ > トレーニング用品', [
   ('ダンベル 5kg×2', 'good', 1500, 'quick', {'brand':'FIELDOOR','size':'5kg'}),
   ('ヨガマット', 'good', 800, 'quick', {'brand':'Manduka','size':'4mm'}),
  ], ('トレーニング用品', 'トレーニング用品', 8000)),
 (S+'スポーツ > 球技', [
   ('サッカーボール 5号', 'good', 1000, 'quick', {'brand':'adidas','size':'5号'}),
   ('テニスラケット', 'good', 4000, 'balanced', {'brand':'YONEX','size':'G2'}),
  ], ('球技の道具', '球技', 15000)),
 (S+'スポーツ > ゴルフ', [
   ('ゴルフクラブ ドライバー', 'good', 6000, 'balanced', {'brand':'Callaway','size':'S'}),
   ('ゴルフボール 1ダース', 'new', 1500, 'quick', {'brand':'Titleist'}),
  ], ('ゴルフ用品', 'ゴルフ', 25000)),
 (S+'スポーツ > ウェア', [
   ('ランニングウェア 上下', 'good', 1500, 'quick', {'brand':'NIKE','size':'M','color':'黒'}),
   ('ジャージ', 'good', 1500, 'quick', {'brand':'adidas','size':'L','color':'紺'}),
  ], ('スポーツウェア', 'スポーツウェア', 8000)),
 (S+'スポーツ > その他のスポーツ用品', [
   ('ランニングシューズ', 'good', 3000, 'quick', {'brand':'ASICS','size':'26cm'}),
   ('スポーツバッグ', 'good', 1000, 'quick', {'brand':'PUMA'}),
  ], ('スポーツ用品', 'スポーツ用品', 10000)),
 (S+'アウトドア > キャンプ用品', [
   ('コールマン テント 2人用', 'good', 6000, 'balanced', {'brand':'Coleman','capacity_l':''}),
   ('スノーピーク チタンマグ', 'good', 1500, 'quick', {'brand':'snow peak'}),
   ('折りたたみチェア', 'good', 1500, 'quick', {'brand':'Helinox'}),
  ], ('キャンプ用品', 'キャンプ用品', 25000)),
 (S+'アウトドア > 釣り具', [
   ('シマノ スピニングリール', 'good', 4000, 'balanced', {'brand':'SHIMANO'}),
   ('釣り竿 2.7m', 'good', 2000, 'quick', {'brand':'DAIWA'}),
  ], ('釣り道具', '釣り具', 15000)),
 (S+'アウトドア > 自転車', [
   ('クロスバイク 700C', 'good', 15000, 'balanced', {'brand':'GIANT','size':'M','color':'黒'}),
   ('折りたたみ自転車 20インチ', 'fair', 6000, 'quick', {'brand':'DAHON','size':'20インチ','color':'白'}),
  ], ('自転車', '自転車', 50000)),
 (S+'アウトドア > その他のアウトドア用品', [
   ('ヘッドライト', 'good', 800, 'quick', {'brand':'Black Diamond'}),
   ('クーラーボックス 20L', 'good', 2000, 'quick', {'brand':'Coleman'}),
  ], ('アウトドア用品', 'アウトドア用品', 10000)),
 ('その他', [
   ('ステッカーセット', 'new', 300, 'quick', {'color':'カラフル'}),
   ('キーホルダー', 'good', 300, 'quick', {'color':'銀'}),
  ], ('なんでも。使えるものなら', 'その他', 5000)),
]
# 中分類・大分類でまとめた探しもの（来場者の品が、ぴったりの分類でなくても見つかるように）
MID = [
 (E+'スマホ周辺機器・充電器', 'スマホの周辺機器ならなんでも', 'スマホ周辺機器', 10000),
 (E+'オーディオ', 'イヤホンかヘッドホンかスピーカー', 'オーディオ', 30000),
 (E+'カメラ', 'カメラかレンズ', 'カメラ', 80000),
 (E+'PC・周辺機器', 'パソコンか周辺機器', 'PC・周辺機器', 80000),
 (E+'スマホ・タブレット', 'スマホかタブレット', 'スマホ・タブレット', 60000),
 (E+'生活家電', '家電', '生活家電', 30000),
 (G+'ゲーム', 'ゲーム関係ならなんでも', 'ゲーム', 50000),
 (F+'バッグ', 'バッグならなんでも', 'バッグ', 15000),
 (F+'靴', '靴ならなんでも', '靴', 15000),
 (B+'本', '本ならなんでも', '本', 5000),
]
items=[]; intents=[]; NTH={}
for path, its, (text, summary, maxp) in D:
    for n,cond,minp,style,attrs in its:
        it={'category':path,'name':n,'condition':cond,'description':'デモ用の相手役の出品です。','style':style,'attributes':{k:v for k,v in attrs.items() if v}}
        if minp: it['min_price']=minp
        it['attributes'].setdefault('damage','目立った傷なし' if cond in ('new','like_new','good') else '使用感あり')
        it['attributes'].setdefault('accessories','なし')
        NTH[(path,n)]=NTH.get((path,n),0)+1  # 同じ分類・同じ名前の出品は、何番目かで写真を分ける
        if (path,n,NTH[(path,n)]) in IMG: it['image']=IMG[(path,n,NTH[(path,n)])]
        items.append(it)
    intents.append({'category':path,'text':text,'summary':summary,'condition':'poor','max_price':maxp,'style':'quick','required':[],'preferred':[]})
for path,text,summary,maxp in MID:
    intents.append({'category':path,'text':text,'summary':summary,'condition':'poor','max_price':maxp,'style':'balanced','required':[],'preferred':[]})
seller={'email':'partner-seller@wanted.example','display_name':'テスト用の売り手','bio':'デモ用の相手役です。取引内容の確認は自動で行います。'}
buyer={'email':'partner-buyer@wanted.example','display_name':'テスト用の買い手','bio':'デモ用の相手役です。取引内容の確認は自動で行います。'}
json.dump({'seller':seller,'buyer':buyer,'items':items,'intents':intents}, open(sys.argv[1],'w'), ensure_ascii=False, indent=1)
print(len(items),'items',len(intents),'intents',len(D),'leaves covered')
