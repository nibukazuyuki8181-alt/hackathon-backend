# デモ用の相手役データ（seed_demo.json）を作る。分類ごとに、出品（安めの品・定番の品）と「なんでも」の探しものを置く。
# 使い方: python3 scripts/gen_seed_demo.py internal/usecase/seed_demo.json
# 出品の写真は scripts/seed_images.json（分類・商品名 → 保存先の名前）から付ける。写真そのものは Cloud Storage の seed/items/ に置いてある
# （scripts/gen_seed_images.py で作る）。ここに載っていない出品は、写真なしになる。
# 出品ごとの説明と、付属品・傷や汚れの項目は scripts/seed_texts.json（scripts/gen_seed_texts.py で下書きし、手で直したもの）から付ける。
import json, os, re, sys
IMG = {(e['category'], e['name'], e.get('nth', 1)): e['image'] for e in json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'seed_images.json')))}
_texts = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'seed_texts.json')
TEXT = {(e['category'], e['name'], e.get('nth', 1)): e for e in json.load(open(_texts))} if os.path.exists(_texts) else {}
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
# 12/6 に足した出品（推薦の確かめ用に、同じ分類の中でも色・大きさ・状態・価格・用途をばらけさせる）。分類ごとに D の出品のあとへ足す。
MORE = {
 E+'スマホ・タブレット > スマートフォン': [
   ('iPhone 15 128GB ブルー', 'like_new', 82000, 'balanced', {'brand':'Apple','model':'iPhone 15','storage_gb':'128'}),
   ('iPhone 14 128GB ミッドナイト', 'good', 55000, 'balanced', {'brand':'Apple','model':'iPhone 14','storage_gb':'128'}),
   ('iPhone 11 64GB ホワイト', 'fair', 14000, 'quick', {'brand':'Apple','model':'iPhone 11','storage_gb':'64'}),
   ('Google Pixel 8 128GB', 'good', 42000, 'balanced', {'brand':'Google','model':'Pixel 8','storage_gb':'128'}),
   ('らくらくスマートフォン F-52B', 'good', 9000, 'quick', {'brand':'FCNT','model':'らくらくスマートフォン F-52B','storage_gb':'64'}),
 ],
 E+'スマホ・タブレット > タブレット': [
   ('iPad mini（第6世代）64GB', 'good', 45000, 'balanced', {'brand':'Apple','model':'iPad mini 第6世代','storage_gb':'64'}),
   ('iPad Pro 11インチ（第2世代）128GB', 'good', 55000, 'balanced', {'brand':'Apple','model':'iPad Pro 11インチ 第2世代','storage_gb':'128'}),
   ('Kindle Paperwhite（第11世代）8GB', 'good', 8000, 'quick', {'brand':'Amazon','model':'Kindle Paperwhite 第11世代','storage_gb':'8'}),
 ],
 E+'スマホ・タブレット > スマートウォッチ': [
   ('Apple Watch Series 8 45mm ミッドナイト', 'good', 25000, 'balanced', {'brand':'Apple','model':'Apple Watch Series 8'}),
   ('Garmin Forerunner 255', 'good', 20000, 'balanced', {'brand':'Garmin','model':'Forerunner 255'}),
   ('Fitbit Charge 6', 'like_new', 12000, 'quick', {'brand':'Fitbit','model':'Charge 6'}),
 ],
 E+'スマホ周辺機器・充電器 > 充電器': [
   ('Anker 511 Charger（Nano 3, 30W）', 'like_new', 1500, 'quick', {'brand':'Anker','model':'511 Charger Nano 3','max_output_w':'30','ports':'USB-C×1'}),
   ('Belkin 3in1 MagSafe ワイヤレス充電スタンド', 'good', 8000, 'balanced', {'brand':'Belkin','model':'BoostCharge Pro 3-in-1','max_output_w':'15','ports':'ワイヤレス（MagSafe）'}),
   ('Apple MagSafe充電器', 'good', 2500, 'quick', {'brand':'Apple','model':'MagSafe充電器','max_output_w':'15','ports':'ワイヤレス（MagSafe）'}),
 ],
 E+'スマホ周辺機器・充電器 > モバイルバッテリー': [
   ('Anker 622 MagGo マグネット式バッテリー', 'good', 3000, 'quick', {'brand':'Anker','model':'622 Magnetic Battery','capacity_mah':'5000','max_output_w':'7.5','ports':'USB-C×1・ワイヤレス'}),
   ('Anker PowerCore III Elite 25600 87W', 'good', 6000, 'balanced', {'brand':'Anker','model':'PowerCore III Elite 25600 87W','capacity_mah':'25600','max_output_w':'87','ports':'USB-C×2・USB-A×2'}),
   ('Anker PowerCore Fusion 5000（充電器一体型）', 'fair', 1200, 'quick', {'brand':'Anker','model':'PowerCore Fusion 5000','capacity_mah':'5000','max_output_w':'15','ports':'USB-C×1・USB-A×1'}),
 ],
 E+'スマホ周辺機器・充電器 > ケーブル・アダプタ': [
   ('HDMIケーブル 2m', 'good', 300, 'quick', {'brand':'エレコム','ports':'HDMI'}),
   ('USB-C to HDMI 変換アダプタ', 'good', 800, 'quick', {'brand':'UGREEN','ports':'USB-C・HDMI'}),
 ],
 E+'スマホ周辺機器・充電器 > スマホケース・保護フィルム': [
   ('iPhone 15 用 MagSafe対応 シリコンケース', 'good', 1500, 'quick', {'brand':'Apple','model':'iPhone 15','color':'青'}),
   ('iPhone 13 用 ガラスフィルム 2枚入り', 'new', 400, 'quick', {'brand':'NIMASO','model':'iPhone 13','color':'透明'}),
   ('Pixel 7a 用 耐衝撃ケース', 'good', 800, 'quick', {'brand':'Spigen','model':'Pixel 7a','color':'黒'}),
   ('防水スマホポーチ', 'like_new', 300, 'quick', {'color':'透明・水色'}),
 ],
 E+'オーディオ > イヤホン': [
   ('AirPods Pro（第1世代）', 'fair', 6000, 'quick', {'brand':'Apple','model':'AirPods Pro 第1世代','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('Sony WF-C700N ホワイト', 'like_new', 7000, 'balanced', {'brand':'Sony','model':'WF-C700N','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('Galaxy Buds2', 'good', 4000, 'quick', {'brand':'Samsung','model':'Galaxy Buds2','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('Shokz OpenRun Pro 骨伝導イヤホン', 'good', 9000, 'balanced', {'brand':'Shokz','model':'OpenRun Pro','connection':'Bluetooth','noise_cancelling':'なし'}),
   ('Apple EarPods（Lightning）', 'new', 1000, 'quick', {'brand':'Apple','model':'EarPods Lightning','connection':'有線（Lightning）','noise_cancelling':'なし'}),
 ],
 E+'オーディオ > ヘッドホン': [
   ('Sony WH-1000XM5 ブラック', 'like_new', 30000, 'balanced', {'brand':'Sony','model':'WH-1000XM5','connection':'Bluetooth・有線','noise_cancelling':'あり'}),
   ('AirPods Max スペースグレイ', 'good', 40000, 'balanced', {'brand':'Apple','model':'AirPods Max','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('Sony MDR-7506 モニターヘッドホン', 'good', 7000, 'quick', {'brand':'Sony','model':'MDR-7506','connection':'有線','noise_cancelling':'なし'}),
   ('子ども用ヘッドホン（音量制限つき）', 'good', 1200, 'quick', {'brand':'JVC','model':'HA-KD7','connection':'有線','noise_cancelling':'なし'}),
 ],
 E+'オーディオ > スピーカー': [
   ('Bose SoundLink Flex 防水スピーカー', 'good', 9000, 'balanced', {'brand':'Bose','model':'SoundLink Flex','connection':'Bluetooth'}),
   ('Marshall Emberton II', 'good', 11000, 'balanced', {'brand':'Marshall','model':'Emberton II','connection':'Bluetooth'}),
 ],
 E+'カメラ > デジタル一眼': [
   ('Nikon D3500 ダブルズームキット', 'good', 35000, 'balanced', {'brand':'Nikon','model':'D3500','lens_included':'あり（18-55mm・70-300mm）','sensor_size':'APS-C'}),
 ],
 E+'カメラ > ミラーレス一眼': [
   ('FUJIFILM X-T30 レンズキット シルバー', 'good', 75000, 'balanced', {'brand':'FUJIFILM','model':'X-T30','lens_included':'あり（XC15-45mm）','sensor_size':'APS-C'}),
   ('Sony α7 III ボディ', 'good', 130000, 'balanced', {'brand':'Sony','model':'α7 III','lens_included':'なし','sensor_size':'フルサイズ'}),
   ('Panasonic LUMIX GF10 レンズキット', 'good', 28000, 'quick', {'brand':'Panasonic','model':'LUMIX DC-GF10','lens_included':'あり（12-32mm）','sensor_size':'マイクロフォーサーズ'}),
 ],
 E+'カメラ > コンパクトデジタルカメラ': [
   ('RICOH GR III', 'good', 75000, 'balanced', {'brand':'RICOH','model':'GR III','sensor_size':'APS-C'}),
   ('Sony VLOGCAM ZV-1', 'good', 50000, 'balanced', {'brand':'Sony','model':'ZV-1','sensor_size':'1型'}),
   ('Canon PowerShot G7 X Mark II', 'good', 40000, 'balanced', {'brand':'Canon','model':'PowerShot G7 X Mark II','sensor_size':'1型'}),
   ('OM SYSTEM Tough TG-6 防水カメラ', 'good', 35000, 'balanced', {'brand':'OLYMPUS','model':'Tough TG-6','sensor_size':'1/2.3型'}),
   ('チェキ instax mini 12', 'like_new', 6000, 'quick', {'brand':'FUJIFILM','model':'instax mini 12','sensor_size':'インスタントフィルム'}),
 ],
 E+'カメラ > レンズ': [
   ('SIGMA 18-50mm F2.8 DC DN（ソニーE）', 'good', 50000, 'balanced', {'brand':'SIGMA','model':'18-50mm F2.8 DC DN Contemporary'}),
 ],
 E+'カメラ > アクションカメラ': [
   ('GoPro HERO11 Black', 'good', 35000, 'balanced', {'brand':'GoPro','model':'HERO11 Black'}),
   ('Insta360 X3', 'good', 32000, 'balanced', {'brand':'Insta360','model':'X3'}),
 ],
 E+'PC・周辺機器 > ノートPC': [
   ('MacBook Air M2 13インチ ミッドナイト 256GB', 'like_new', 95000, 'balanced', {'brand':'Apple','model':'MacBook Air M2','storage_gb':'256'}),
   ('Surface Laptop Go 2 128GB', 'good', 40000, 'balanced', {'brand':'Microsoft','model':'Surface Laptop Go 2','storage_gb':'128'}),
 ],
 E+'PC・周辺機器 > デスクトップPC': [
   ('iMac 24インチ M1 ブルー 256GB', 'good', 85000, 'balanced', {'brand':'Apple','model':'iMac 24インチ M1','storage_gb':'256'}),
 ],
 E+'PC・周辺機器 > モニター': [
   ('モバイルモニター 15.6インチ', 'like_new', 9000, 'quick', {'brand':'EHOMEWEI','model':'15.6インチ USB-C','dimensions':'15.6インチ'}),
 ],
 E+'PC・周辺機器 > キーボード': [
   ('Keychron K2 メカニカルキーボード 茶軸', 'good', 6000, 'quick', {'brand':'Keychron','model':'K2','connection':'Bluetooth・USB-C'}),
   ('Logicool ERGO K860 エルゴノミクスキーボード', 'good', 7000, 'balanced', {'brand':'Logicool','model':'ERGO K860','connection':'Bluetooth・USBレシーバー'}),
 ],
 E+'PC・周辺機器 > マウス': [
   ('Logicool MX ERGO トラックボール', 'good', 6000, 'balanced', {'brand':'Logicool','model':'MX ERGO','connection':'Bluetooth・USBレシーバー'}),
 ],
 E+'PC・周辺機器 > その他の周辺機器': [
   ('モニターアーム シングル', 'good', 2500, 'quick', {'brand':'エルゴトロン','model':'LX','connection':'なし','device_type':'モニターアーム'}),
   ('ペンタブレット Wacom Intuos S', 'good', 4000, 'quick', {'brand':'Wacom','model':'Intuos Small','connection':'USB','device_type':'ペンタブレット'}),
 ],
 E+'生活家電 > キッチン家電': [
   ('象印 炊飯器 3合 極め炊き', 'good', 4000, 'quick', {'brand':'象印','model':'NL-BD05'}),
   ('アイリスオーヤマ 電子レンジ 17L', 'good', 3000, 'quick', {'brand':'アイリスオーヤマ','model':'IMB-T178'}),
   ('ネスプレッソ エッセンサ ミニ', 'good', 5000, 'quick', {'brand':'Nespresso','model':'Essenza Mini'}),
   ('BRUNO コンパクトホットプレート', 'good', 4500, 'quick', {'brand':'BRUNO','model':'BOE021'}),
   ('フィリップス ノンフライヤー', 'good', 6000, 'balanced', {'brand':'Philips','model':'HD9220'}),
   ('ブラウン ハンドブレンダー', 'like_new', 3500, 'quick', {'brand':'BRAUN','model':'MQ5000'}),
   ('パナソニック ホームベーカリー', 'good', 8000, 'balanced', {'brand':'Panasonic','model':'SD-MDX4'}),
 ],
 E+'生活家電 > 掃除機': [
   ('ルンバ i2', 'good', 18000, 'balanced', {'brand':'iRobot','model':'Roomba i2'}),
   ('アイリスオーヤマ 充電式スティッククリーナー', 'good', 4000, 'quick', {'brand':'アイリスオーヤマ','model':'SCD-L1P'}),
 ],
 E+'生活家電 > 美容家電': [
   ('ReFa ストレートアイロン', 'good', 9000, 'balanced', {'brand':'ReFa','model':'BEAUTECH STRAIGHT IRON'}),
   ('パナソニック ラムダッシュ 5枚刃 シェーバー', 'good', 9000, 'balanced', {'brand':'Panasonic','model':'ES-LV5H'}),
 ],
 E+'生活家電 > 照明': [
   ('BenQ ScreenBar モニターライト', 'good', 7000, 'balanced', {'brand':'BenQ','model':'ScreenBar','color':'黒'}),
   ('フロアライト 木目', 'good', 2500, 'quick', {'brand':'ニトリ','color':'木目・白'}),
 ],
 E+'生活家電 > その他の生活家電': [
   ('セラミックファンヒーター', 'good', 2500, 'quick', {'brand':'山善','model':'DF-J121'}),
   ('電気毛布 ひざ掛け', 'like_new', 1500, 'quick', {'brand':'椙山紡織','model':'NA-055H'}),
   ('衣類乾燥除湿機', 'good', 9000, 'balanced', {'brand':'アイリスオーヤマ','model':'IJC-H65'}),
   ('布団乾燥機', 'good', 4000, 'quick', {'brand':'アイリスオーヤマ','model':'FK-C3'}),
   ('シャープ 加湿空気清浄機', 'good', 9000, 'balanced', {'brand':'SHARP','model':'KC-J50'}),
 ],
 G+'ゲーム > ゲーム機本体': [
   ('Xbox Series S 512GB', 'good', 22000, 'balanced', {'brand':'Microsoft','model':'Xbox Series S','storage_gb':'512'}),
 ],
 G+'ゲーム > ゲームソフト': [
   ('Nintendo Switch Sports', 'good', 3000, 'quick', {'platform':'Nintendo Switch'}),
   ('桃太郎電鉄ワールド', 'good', 3500, 'quick', {'platform':'Nintendo Switch'}),
   ('スーパーマリオブラザーズ ワンダー', 'good', 4000, 'quick', {'platform':'Nintendo Switch'}),
   ('リングフィット アドベンチャー', 'good', 4500, 'balanced', {'platform':'Nintendo Switch'}),
 ],
 G+'ゲーム > コントローラー・周辺機器': [
   ('Xbox ワイヤレスコントローラー カーボンブラック', 'good', 3500, 'quick', {'brand':'Microsoft','platform':'Xbox・PC','connection':'Bluetooth・USB-C'}),
   ('ホリ ワイヤレスホリパッド for Switch', 'like_new', 2500, 'quick', {'brand':'HORI','platform':'Nintendo Switch','connection':'Bluetooth'}),
 ],
 G+'おもちゃ > フィギュア': [
   ('アニア 恐竜 6体セット', 'good', 1200, 'quick', {'brand':'タカラトミー','age':'3歳以上'}),
   ('動物フィギュア 野生動物セット', 'good', 1000, 'quick', {'brand':'シュライヒ','age':'3歳以上'}),
 ],
 G+'おもちゃ > プラモデル': [
   ('タミヤ ミニ四駆 未組立', 'new', 800, 'quick', {'brand':'タミヤ','age':'8歳以上'}),
 ],
 G+'おもちゃ > ぬいぐるみ': [
   ('テディベア 30cm', 'good', 3000, 'balanced', {'brand':'Steiff'}),
   ('クマのぬいぐるみ 特大 80cm', 'good', 1500, 'quick', {'brand':'コストコ'}),
   ('柴犬のぬいぐるみ', 'like_new', 800, 'quick', {}),
 ],
 G+'おもちゃ > ボードゲーム・カードゲーム': [
   ('人生ゲーム', 'good', 2000, 'quick', {'brand':'タカラトミー','age':'6歳以上'}),
   ('UNO', 'good', 400, 'quick', {'brand':'マテル','age':'7歳以上'}),
   ('将棋 盤と駒のセット', 'good', 1500, 'quick', {'age':'6歳以上'}),
   ('ito（イト）', 'like_new', 1200, 'quick', {'brand':'アークライト','age':'8歳以上'}),
 ],
 G+'おもちゃ > その他のおもちゃ': [
   ('ベビージム', 'good', 2000, 'quick', {'brand':'Fisher-Price','age':'0歳から'}),
   ('木のつみき 50ピース', 'good', 1500, 'quick', {'brand':'HABA','age':'1歳以上'}),
   ('プラレール ベーシックセット', 'good', 1500, 'quick', {'brand':'タカラトミー','age':'3歳以上'}),
   ('ラジコンカー オフロード', 'good', 2000, 'quick', {'brand':'京商','age':'8歳以上'}),
   ('知育 型はめパズル', 'good', 600, 'quick', {'brand':'ボーネルンド','age':'1歳半以上'}),
 ],
 B+'本 > 小説': [
   ('そして、バトンは渡された', 'good', 400, 'quick', {'author':'瀬尾まいこ'}),
   ('夜は短し歩けよ乙女', 'good', 300, 'quick', {'author':'森見登美彦'}),
   ('君の膵臓をたべたい', 'good', 300, 'quick', {'author':'住野よる'}),
   ('告白', 'fair', 200, 'quick', {'author':'湊かなえ'}),
   ('博士の愛した数式', 'good', 300, 'quick', {'author':'小川洋子'}),
   ('容疑者Xの献身', 'good', 300, 'quick', {'author':'東野圭吾'}),
   ('赤毛のアン', 'good', 400, 'quick', {'author':'L・M・モンゴメリ'}),
 ],
 B+'本 > 漫画': [
   ('鬼滅の刃 全23巻', 'good', 4000, 'balanced', {'author':'吾峠呼世晴'}),
   ('SLAM DUNK 新装再編版 全20巻', 'good', 5000, 'balanced', {'author':'井上雄彦'}),
   ('よつばと! 1〜15巻', 'good', 3000, 'quick', {'author':'あずまきよひこ'}),
   ('宇宙兄弟 1〜20巻', 'fair', 2500, 'quick', {'author':'小山宙哉'}),
 ],
 B+'本 > 実用書・ビジネス書': [
   ('嫌われる勇気', 'good', 700, 'quick', {'author':'岸見一郎・古賀史健'}),
   ('独習Python', 'good', 1500, 'quick', {'author':'山田祥寛'}),
   ('ひとり暮らしの自炊レシピ本', 'good', 500, 'quick', {}),
   ('はじめてのキャンプ入門', 'good', 500, 'quick', {}),
 ],
 B+'本 > 参考書・教科書': [
   ('英単語ターゲット1900', 'fair', 400, 'quick', {'author':'ターゲット編集部'}),
   ('物理のエッセンス 力学・波動', 'good', 600, 'quick', {'author':'浜島清利'}),
 ],
 B+'本 > 絵本・児童書': [
   ('いないいないばあ', 'good', 400, 'quick', {'author':'松谷みよ子'}),
   ('からすのパンやさん', 'good', 500, 'quick', {'author':'かこさとし'}),
   ('おおきなかぶ', 'fair', 300, 'quick', {'author':'A・トルストイ（再話）'}),
   ('エルマーのぼうけん', 'good', 500, 'quick', {'author':'ルース・スタイルス・ガネット'}),
 ],
 B+'本 > 雑誌': [
   ('Casa BRUTUS インテリア特集号', 'good', 400, 'quick', {}),
 ],
 B+'音楽 > CD': [
   ('クラシック CD ベートーヴェン 交響曲全集', 'good', 1500, 'quick', {'author':'ベートーヴェン'}),
 ],
 B+'音楽 > レコード': [
   ('ジャズ LPレコード', 'good', 2000, 'quick', {'author':'Bill Evans'}),
 ],
 B+'音楽 > 楽器': [
   ('YAMAHA 電子ピアノ P-45', 'good', 20000, 'balanced', {'brand':'YAMAHA','model':'P-45'}),
   ('エレキギター ストラトキャスタータイプ', 'good', 12000, 'balanced', {'brand':'Squier','model':'Stratocaster'}),
 ],
 B+'映像 > DVD': [
   ('ヨガ・ストレッチ DVD', 'good', 500, 'quick', {}),
 ],
 B+'映像 > ブルーレイ': [
   ('自然ドキュメンタリー ブルーレイ BOX', 'good', 3000, 'quick', {}),
 ],
 F+'メンズ服 > トップス': [
   ('ユニクロ メリノウール セーター 紺', 'good', 1000, 'quick', {'brand':'ユニクロ','size':'L','color':'紺','material':'ウール'}),
   ('ラルフローレン ポロシャツ 白', 'good', 2000, 'quick', {'brand':'Ralph Lauren','size':'M','color':'白','material':'綿'}),
   ('スウェットパーカー グレー', 'good', 1500, 'quick', {'brand':'Champion','size':'L','color':'グレー','material':'綿'}),
   ('フランネル チェックシャツ', 'good', 800, 'quick', {'brand':'GU','size':'M','color':'赤・黒','material':'綿'}),
 ],
 F+'メンズ服 > アウター': [
   ('ユニクロ フリースジャケット 黒', 'good', 1000, 'quick', {'brand':'ユニクロ','size':'L','color':'黒','material':'ポリエステル'}),
   ('パタゴニア レトロX ジャケット', 'good', 12000, 'balanced', {'brand':'patagonia','size':'M','color':'ベージュ','material':'ポリエステル'}),
   ('ゴアテックス レインジャケット', 'good', 9000, 'balanced', {'brand':'mont-bell','size':'M','color':'紺','material':'ゴアテックス'}),
   ('ウール チェスターコート 紺', 'good', 6000, 'balanced', {'brand':'green label relaxing','size':'L','color':'紺','material':'ウール'}),
 ],
 F+'メンズ服 > パンツ': [
   ('ユニクロ 感動パンツ グレー', 'good', 900, 'quick', {'brand':'ユニクロ','size':'L','color':'グレー','material':'ポリエステル'}),
   ('チノパン ベージュ', 'good', 1000, 'quick', {'brand':'GAP','size':'32インチ','color':'ベージュ','material':'綿'}),
 ],
 F+'メンズ服 > スーツ': [
   ('ネイビー ストレッチスーツ', 'good', 6000, 'balanced', {'brand':'SUIT SELECT','size':'A6','color':'紺','material':'ポリエステル・ウール'}),
 ],
 F+'メンズ服 > その他のメンズ服': [
   ('フランネル パジャマ 上下', 'like_new', 1200, 'quick', {'brand':'無印良品','size':'L','color':'グレー','material':'綿'}),
 ],
 F+'レディース服 > トップス': [
   ('カシミヤ ニット ベージュ', 'good', 3000, 'balanced', {'brand':'ユニクロ','size':'M','color':'ベージュ','material':'カシミヤ'}),
   ('ボーダー カットソー', 'good', 2500, 'quick', {'brand':'SAINT JAMES','size':'T2','color':'白・紺','material':'綿'}),
   ('タートルネック ニット 黒', 'good', 800, 'quick', {'brand':'GU','size':'S','color':'黒','material':'アクリル'}),
 ],
 F+'レディース服 > アウター': [
   ('ユニクロ ウルトラライトダウン', 'good', 1500, 'quick', {'brand':'ユニクロ','size':'M','color':'ネイビー','material':'ナイロン・ダウン'}),
   ('ノーカラー ウールコート グレー', 'good', 4000, 'balanced', {'brand':'Rope Picnic','size':'38','color':'グレー','material':'ウール'}),
   ('撥水 マウンテンパーカー', 'good', 3000, 'quick', {'brand':'THE NORTH FACE','size':'M','color':'カーキ','material':'ナイロン'}),
 ],
 F+'レディース服 > ワンピース': [
   ('花柄 ワンピース', 'good', 1500, 'quick', {'brand':'earth music&ecology','size':'M','color':'紺・花柄','material':'ポリエステル'}),
   ('ニットワンピース', 'good', 2000, 'quick', {'brand':'SNIDEL','size':'F','color':'アイボリー','material':'ニット'}),
 ],
 F+'レディース服 > スカート': [
   ('フレアスカート', 'good', 1000, 'quick', {'brand':'ZARA','size':'M','color':'ブラウン','material':'ポリエステル'}),
 ],
 F+'レディース服 > パンツ': [
   ('テーパードパンツ 黒', 'good', 1200, 'quick', {'brand':'nano・universe','size':'36','color':'黒','material':'ポリエステル'}),
 ],
 F+'レディース服 > その他のレディース服': [
   ('カシミヤ ストール', 'good', 2500, 'quick', {'brand':'Johnstons','size':'F','color':'キャメル','material':'カシミヤ'}),
 ],
 F+'靴 > スニーカー': [
   ('ナイキ エアマックス90', 'good', 6000, 'balanced', {'brand':'NIKE','size':'27cm','color':'白・グレー'}),
   ('On クラウド ランニングシューズ', 'good', 7000, 'balanced', {'brand':'On','size':'26.5cm','color':'黒'}),
   ('ニューバランス 574 グレー', 'good', 3500, 'quick', {'brand':'New Balance','size':'23.5cm','color':'グレー'}),
   ('VANS オールドスクール 黒', 'fair', 2000, 'quick', {'brand':'VANS','size':'25cm','color':'黒'}),
   ('キッズスニーカー 18cm', 'good', 800, 'quick', {'brand':'IFME','size':'18cm','color':'青'}),
 ],
 F+'靴 > 革靴': [
   ('ハルタ ローファー', 'good', 3000, 'quick', {'brand':'HARUTA','size':'24cm','color':'黒'}),
   ('スコッチグレイン 内羽根 ストレートチップ 茶', 'good', 12000, 'balanced', {'brand':'SCOTCH GRAIN','size':'26cm','color':'茶'}),
 ],
 F+'靴 > ブーツ': [
   ('UGG ムートンブーツ', 'good', 6000, 'balanced', {'brand':'UGG','size':'24cm','color':'チェスナット'}),
   ('ティンバーランド 6インチ プレミアムブーツ', 'good', 9000, 'balanced', {'brand':'Timberland','size':'27cm','color':'ウィート'}),
   ('ブランドストーン サイドゴアブーツ', 'good', 12000, 'balanced', {'brand':'Blundstone','size':'UK7','color':'黒'}),
 ],
 F+'靴 > サンダル': [
   ('クロックス クラシック', 'good', 1500, 'quick', {'brand':'crocs','size':'26cm','color':'紺'}),
 ],
 F+'靴 > その他の靴': [
   ('パンプス型 レインシューズ', 'good', 1500, 'quick', {'brand':'ダイアナ','size':'23.5cm','color':'ベージュ'}),
   ('ベビーシューズ 12.5cm', 'good', 600, 'quick', {'brand':'New Balance','size':'12.5cm','color':'ピンク'}),
 ],
 F+'バッグ > リュック': [
   ('撥水 ビジネスリュック', 'good', 3000, 'quick', {'brand':'ACE','color':'黒','material':'ナイロン','capacity_l':'20'}),
   ('グレゴリー デイパック', 'good', 6000, 'balanced', {'brand':'GREGORY','color':'紺','material':'ナイロン','capacity_l':'26'}),
   ('キッズリュック', 'good', 800, 'quick', {'brand':'OUTDOOR PRODUCTS','color':'赤','material':'ポリエステル','capacity_l':'10'}),
 ],
 F+'バッグ > ショルダーバッグ': [
   ('ミニショルダーバッグ ベージュ', 'good', 1200, 'quick', {'brand':'LOWRYS FARM','color':'ベージュ','material':'合成皮革'}),
   ('カメラバッグ ショルダー', 'good', 2500, 'quick', {'brand':'ハクバ','color':'グレー','material':'ナイロン'}),
 ],
 F+'バッグ > トートバッグ': [
   ('ルートート 撥水トート', 'good', 1000, 'quick', {'brand':'ROOTOTE','color':'黒','material':'ナイロン'}),
 ],
 F+'バッグ > ハンドバッグ': [
   ('フルラ メトロポリス', 'good', 9000, 'balanced', {'brand':'FURLA','color':'白','material':'革'}),
   ('かごバッグ', 'good', 1200, 'quick', {'color':'ナチュラル','material':'ラタン'}),
 ],
 F+'バッグ > その他のバッグ': [
   ('キャリーケース 機内持ち込みサイズ', 'good', 6000, 'balanced', {'brand':'サムソナイト','color':'シルバー','material':'ポリカーボネート','capacity_l':'35'}),
   ('マザーズバッグ', 'good', 1500, 'quick', {'brand':'anello','color':'グレー','material':'ポリエステル','capacity_l':'15'}),
   ('ウエストポーチ', 'good', 800, 'quick', {'brand':'THE NORTH FACE','color':'黒','material':'ナイロン','capacity_l':'2'}),
 ],
 F+'財布・小物 > 財布': [
   ('土屋鞄 二つ折り財布 茶', 'good', 9000, 'balanced', {'brand':'土屋鞄製造所','color':'茶','material':'牛革'}),
   ('ミニ財布 三つ折り', 'like_new', 2500, 'quick', {'brand':'CLEDRAN','color':'ピンクベージュ','material':'牛革'}),
   ('ポール・スミス 長財布 黒', 'good', 6000, 'balanced', {'brand':'Paul Smith','color':'黒','material':'牛革'}),
   ('小銭入れ 革', 'good', 800, 'quick', {'color':'紺','material':'牛革'}),
 ],
 F+'財布・小物 > 帽子': [
   ('ニット帽', 'good', 600, 'quick', {'brand':'CA4LA','color':'グレー','material':'ウール','size':'F'}),
   ('中折れハット', 'good', 2000, 'quick', {'brand':'override','color':'黒','material':'ウール','size':'58cm'}),
 ],
 F+'財布・小物 > ベルト': [
   ('メッシュベルト', 'good', 1000, 'quick', {'brand':'BEAMS','color':'茶','material':'革'}),
 ],
 F+'財布・小物 > その他の小物': [
   ('革の手袋', 'good', 1500, 'quick', {'brand':'DENTS','color':'黒','material':'羊革'}),
   ('名刺入れ 革', 'good', 2000, 'quick', {'brand':'GANZO','color':'焦げ茶','material':'牛革'}),
   ('ネックウォーマー フリース', 'good', 400, 'quick', {'brand':'mont-bell','color':'グレー','material':'フリース'}),
 ],
 F+'時計・アクセサリー > 腕時計': [
   ('SEIKO プレザージュ 自動巻き 青文字盤 革バンド', 'good', 25000, 'balanced', {'brand':'SEIKO','model':'プレザージュ','material':'ステンレス・革バンド'}),
   ('CITIZEN エコ・ドライブ 青文字盤 メタルバンド', 'good', 12000, 'balanced', {'brand':'CITIZEN','model':'エコ・ドライブ','material':'ステンレス'}),
   ('CASIO オシアナス 電波ソーラー 青文字盤', 'good', 35000, 'balanced', {'brand':'CASIO','model':'OCEANUS','material':'チタン'}),
   ('SEIKO 5 スポーツ 黒文字盤 メタルバンド', 'good', 15000, 'balanced', {'brand':'SEIKO','model':'5 スポーツ','material':'ステンレス'}),
   ('ORIENT バンビーノ 白文字盤 革バンド', 'good', 9000, 'balanced', {'brand':'ORIENT','model':'Bambino','material':'ステンレス・革バンド'}),
   ('ダニエルウェリントン 白文字盤 革バンド', 'good', 4000, 'quick', {'brand':'Daniel Wellington','model':'Classic','material':'ステンレス・革バンド'}),
   ('TIMEX ウィークエンダー 黒文字盤 ナイロンバンド', 'good', 3000, 'quick', {'brand':'TIMEX','model':'Weekender','material':'真鍮・ナイロンバンド'}),
   ('Swatch 白文字盤 青いバンド', 'good', 2500, 'quick', {'brand':'Swatch','model':'Originals','material':'プラスチック'}),
   ('CITIZEN レディース ゴールド メタルバンド', 'good', 8000, 'balanced', {'brand':'CITIZEN','model':'xC','material':'ステンレス（金色）'}),
   ('G-SHOCK スマートフォンリンク GBD-200', 'good', 9000, 'balanced', {'brand':'CASIO','model':'GBD-200','material':'樹脂'}),
   ('CASIO キッズ用 デジタル腕時計', 'good', 800, 'quick', {'brand':'CASIO','model':'LW-200','material':'樹脂'}),
 ],
 F+'時計・アクセサリー > アクセサリー': [
   ('パールネックレス', 'good', 5000, 'balanced', {'material':'アコヤ真珠・シルバー'}),
   ('レザーブレスレット', 'good', 800, 'quick', {'material':'革'}),
 ],
 C+' > スキンケア': [
   ('日焼け止め 未開封', 'new', 800, 'quick', {'brand':'ANESSA'}),
   ('ロクシタン ハンドクリーム ギフトセット', 'new', 2000, 'quick', {'brand':"L'OCCITANE"}),
   ('シートマスク 7枚入り 未開封', 'new', 500, 'quick', {'brand':'ルルルン'}),
 ],
 C+' > メイク': [
   ('ファンデーション 未使用', 'new', 2500, 'quick', {'brand':'MAQuillAGE','color':'オークル10'}),
   ('マスカラ 未使用', 'new', 800, 'quick', {'brand':'ヒロインメイク','color':'黒'}),
   ('ネイルポリッシュ 3色セット', 'like_new', 900, 'quick', {'brand':'OPI','color':'赤・ベージュ・紺'}),
 ],
 C+' > 香水': [
   ('ジョー マローン イングリッシュペアー＆フリージア 30ml', 'like_new', 6000, 'balanced', {'brand':'Jo Malone London'}),
   ('CHANEL チャンス オー タンドゥル 50ml', 'good', 7000, 'balanced', {'brand':'CHANEL'}),
 ],
 C+' > ヘアケア': [
   ('ヘアオイル 未開封', 'new', 1200, 'quick', {'brand':'N.'}),
   ('ReFa ハートブラシ', 'like_new', 1500, 'quick', {'brand':'ReFa'}),
 ],
 I+'家具 > 机・テーブル': [
   ('電動昇降デスク 幅120cm', 'good', 15000, 'balanced', {'brand':'FlexiSpot','dimensions':'幅120×奥行60cm','color':'白','material':'スチール・木目天板'}),
   ('パソコンデスク 幅80cm', 'good', 2500, 'quick', {'brand':'山善','dimensions':'幅80×奥行45cm','color':'ナチュラル','material':'木目'}),
   ('こたつテーブル 75cm 正方形', 'good', 4000, 'quick', {'brand':'ニトリ','dimensions':'75×75cm','color':'ブラウン','material':'木'}),
 ],
 I+'家具 > 椅子': [
   ('エルゴヒューマン ベーシック', 'good', 25000, 'balanced', {'brand':'Ergohuman','dimensions':'幅65cm','color':'黒','material':'メッシュ'}),
   ('ゲーミングチェア', 'fair', 4000, 'quick', {'brand':'AKRacing','dimensions':'幅70cm','color':'黒・赤','material':'合成皮革'}),
   ('無印良品 体にフィットするソファ', 'good', 5000, 'quick', {'brand':'無印良品','dimensions':'65×65×43cm','color':'グレー','material':'綿・ビーズ'}),
 ],
 I+'家具 > 収納': [
   ('無印良品 スタッキングシェルフ 3段', 'good', 6000, 'balanced', {'brand':'無印良品','dimensions':'幅42×高さ121cm','color':'オーク','material':'木'}),
   ('衣装ケース 3個セット', 'good', 1000, 'quick', {'brand':'天馬','dimensions':'幅39×奥行74×高さ23cm','color':'半透明','material':'プラスチック'}),
 ],
 I+'家具 > ベッド・寝具': [
   ('羽毛布団 シングル 冬用', 'good', 5000, 'balanced', {'brand':'西川','dimensions':'シングル（150×210cm）','color':'白','material':'ダウン90%'}),
   ('低反発まくら', 'good', 1000, 'quick', {'brand':'テンピュール','dimensions':'50×31cm','color':'白','material':'低反発ウレタン'}),
   ('マイクロファイバー 毛布 シングル', 'like_new', 800, 'quick', {'brand':'ニトリ','dimensions':'シングル','color':'ベージュ','material':'ポリエステル'}),
 ],
 I+'家具 > その他の家具': [
   ('2人掛けソファ', 'good', 6000, 'balanced', {'brand':'LOWYA','dimensions':'幅140cm','color':'グレー','material':'ファブリック'}),
   ('ドレッサー 鏡つき', 'good', 3000, 'quick', {'brand':'ニトリ','dimensions':'幅60cm','color':'白','material':'木'}),
 ],
 I+'キッチン・食器 > 食器': [
   ('波佐見焼 茶碗 2個セット', 'good', 1200, 'quick', {'brand':'白山陶器','material':'磁器'}),
   ('子ども用 食器セット', 'good', 800, 'quick', {'brand':'アカチャンホンポ','material':'PBT樹脂'}),
   ('ペアグラス 箱入り', 'new', 1500, 'quick', {'brand':'東洋佐々木ガラス','material':'ガラス'}),
 ],
 I+'キッチン・食器 > 調理器具': [
   ('ストウブ ピコ・ココット ラウンド 20cm', 'good', 12000, 'balanced', {'brand':'STAUB','material':'鋳物ホーロー'}),
   ('ステンレス 片手鍋 16cm', 'good', 800, 'quick', {'brand':'貝印','material':'ステンレス'}),
   ('銅の卵焼き器', 'good', 2500, 'quick', {'brand':'中村銅器製作所','material':'銅'}),
 ],
 I+'キッチン・食器 > その他のキッチン用品': [
   ('サーモス スープジャー 400ml', 'good', 1200, 'quick', {'brand':'サーモス','material':'ステンレス'}),
   ('お弁当箱 2段', 'good', 500, 'quick', {'brand':'無印良品','material':'ポリプロピレン'}),
   ('ハリオ コーヒードリッパー セット', 'good', 1200, 'quick', {'brand':'HARIO','material':'ガラス・樹脂'}),
 ],
 I+'日用品・雑貨 > 文房具': [
   ('パイロット カクノ 万年筆', 'like_new', 500, 'quick', {'brand':'PILOT','color':'水色'}),
   ('ほぼ日手帳 2027 未使用', 'new', 2000, 'quick', {'brand':'ほぼ日','color':'紺'}),
   ('モレスキン ノート ラージ', 'new', 1500, 'quick', {'brand':'MOLESKINE','color':'黒'}),
   ('ファーバーカステル 色鉛筆 36色', 'good', 1500, 'quick', {'brand':'Faber-Castell','color':'36色'}),
   ('CASIO 電卓 12桁', 'good', 800, 'quick', {'brand':'CASIO','color':'黒'}),
   ('PARKER ジョッター ボールペン', 'like_new', 1200, 'quick', {'brand':'PARKER','color':'ステンレス'}),
 ],
 I+'日用品・雑貨 > インテリア雑貨': [
   ('壁掛け時計 木枠', 'good', 1200, 'quick', {'brand':'無印良品','color':'ナチュラル'}),
   ('フェイクグリーン 観葉植物', 'good', 1000, 'quick', {'brand':'IKEA','color':'緑'}),
   ('LEDキャンドル 3個セット', 'like_new', 600, 'quick', {'color':'白'}),
   ('木製 フォトフレーム', 'good', 500, 'quick', {'color':'ナチュラル'}),
 ],
 I+'日用品・雑貨 > その他の日用品': [
   ('ワンタッチ 長傘 65cm', 'good', 800, 'quick', {'brand':'Waterfront','color':'黒'}),
   ('レインポンチョ', 'like_new', 700, 'quick', {'brand':'KiU','color':'カーキ'}),
   ('湯たんぽ カバーつき', 'good', 600, 'quick', {'brand':'マルカ','color':'グレー'}),
   ('ひざ掛け ブランケット', 'good', 600, 'quick', {'brand':'ニトリ','color':'チェック柄'}),
 ],
 S+'スポーツ > トレーニング用品': [
   ('腹筋ローラー', 'good', 500, 'quick', {'brand':'Soomloom'}),
   ('トレーニングチューブ 5本セット', 'like_new', 600, 'quick', {'brand':'La-VIE'}),
   ('バランスボール 65cm', 'good', 800, 'quick', {'brand':'GAIAM','size':'65cm'}),
   ('可変式ダンベル 20kg', 'good', 6000, 'balanced', {'brand':'FLEXBELL','size':'2〜20kg'}),
 ],
 S+'スポーツ > 球技': [
   ('バスケットボール 7号', 'good', 1500, 'quick', {'brand':'molten','size':'7号'}),
   ('軟式 野球グローブ', 'good', 3000, 'quick', {'brand':'ZETT','size':'オールラウンド用'}),
   ('卓球ラケット 2本セット', 'good', 1000, 'quick', {'brand':'バタフライ'}),
   ('バドミントンラケット 2本セット', 'good', 1200, 'quick', {'brand':'YONEX'}),
 ],
 S+'スポーツ > ゴルフ': [
   ('アイアンセット 6本', 'good', 15000, 'balanced', {'brand':'Callaway','size':'R'}),
 ],
 S+'スポーツ > ウェア': [
   ('ナイキ ウインドブレーカー', 'good', 2000, 'quick', {'brand':'NIKE','size':'L','color':'黒'}),
   ('アンダーアーマー コンプレッションシャツ', 'good', 1200, 'quick', {'brand':'UNDER ARMOUR','size':'M','color':'紺'}),
   ('ヨガウェア 上下', 'good', 2000, 'quick', {'brand':'lululemon','size':'S','color':'ピンク'}),
 ],
 S+'スポーツ > その他のスポーツ用品': [
   ('水泳ゴーグル', 'like_new', 600, 'quick', {'brand':'arena'}),
   ('スノーボード 板 150cm', 'good', 12000, 'balanced', {'brand':'BURTON','size':'150cm'}),
 ],
 S+'アウトドア > キャンプ用品': [
   ('LEDランタン', 'good', 2000, 'quick', {'brand':'GENTOS'}),
   ('冬用 寝袋（快適温度-5℃）', 'good', 6000, 'balanced', {'brand':'mont-bell','capacity_l':''}),
   ('夏用 寝袋', 'good', 1500, 'quick', {'brand':'Coleman','capacity_l':''}),
   ('スノーピーク 焚火台 M', 'good', 7000, 'balanced', {'brand':'snow peak'}),
   ('ロゴス 折りたたみテーブル', 'good', 2500, 'quick', {'brand':'LOGOS'}),
 ],
 S+'アウトドア > 釣り具': [
   ('タックルボックス', 'good', 1000, 'quick', {'brand':'MEIHO'}),
 ],
 S+'アウトドア > 自転車': [
   ('ママチャリ 26インチ', 'fair', 5000, 'quick', {'brand':'ブリヂストン','size':'26インチ','color':'シルバー'}),
   ('子ども用自転車 16インチ', 'good', 4000, 'quick', {'brand':'へんしんバイク','size':'16インチ','color':'赤'}),
 ],
 S+'アウトドア > その他のアウトドア用品': [
   ('レジャーシート 大判', 'good', 500, 'quick', {'brand':'LOGOS'}),
   ('双眼鏡 8倍', 'good', 4000, 'quick', {'brand':'Nikon'}),
 ],
 'その他': [
   ('ベビー服 80cm 5枚セット', 'good', 800, 'quick', {'brand':'西松屋','color':'白・水色'}),
   ('授乳クッション', 'good', 1200, 'quick', {'brand':'エンジェルアーム','color':'グレー'}),
   ('スタイ 5枚セット', 'like_new', 500, 'quick', {'color':'パステル'}),
 ],
}
# 12/7 に足した出品（探しもの1件に9件まで交渉できるようにしたので、どの分類も1.5倍ほどに厚くする。見分けにくい品（片耳だけ・ケースだけ・旧型など）も混ぜる）。
MORE2 = {
 E+'スマホ・タブレット > スマートフォン': [
   ('iPhone 13 mini 128GB ピンク', 'good', 36000, 'balanced', {'brand':'Apple','model':'iPhone 13 mini','storage_gb':'128','color':'ピンク'}),
   ('iPhone 15 Pro 256GB ナチュラルチタニウム', 'like_new', 120000, 'firm', {'brand':'Apple','model':'iPhone 15 Pro','storage_gb':'256','color':'ナチュラルチタニウム'}),
   ('iPhone SE（第3世代）64GB レッド', 'good', 20000, 'balanced', {'brand':'Apple','model':'iPhone SE 第3世代','storage_gb':'64','color':'赤'}),
   ('Xperia 10 V 128GB ラベンダー', 'good', 22000, 'balanced', {'brand':'Sony','model':'Xperia 10 V','storage_gb':'128','color':'ラベンダー'}),
   ('Galaxy A54 5G 128GB 画面割れあり', 'poor', 8000, 'quick', {'brand':'Samsung','model':'Galaxy A54 5G','storage_gb':'128','color':'黒'}),
   ('Google Pixel 6a 128GB チョーク', 'fair', 15000, 'quick', {'brand':'Google','model':'Pixel 6a','storage_gb':'128','color':'白'}),
 ],
 E+'スマホ・タブレット > タブレット': [
   ('iPad（第10世代）64GB イエロー', 'like_new', 45000, 'balanced', {'brand':'Apple','model':'iPad 第10世代','storage_gb':'64','color':'黄'}),
   ('iPad Air（第5世代）256GB パープル', 'good', 60000, 'balanced', {'brand':'Apple','model':'iPad Air 第5世代','storage_gb':'256','color':'紫'}),
   ('Galaxy Tab S6 Lite 64GB', 'good', 18000, 'quick', {'brand':'Samsung','model':'Galaxy Tab S6 Lite','storage_gb':'64'}),
   ('Fire 7 キッズモデル 16GB', 'good', 4000, 'quick', {'brand':'Amazon','model':'Fire 7 キッズモデル','storage_gb':'16'}),
 ],
 E+'スマホ・タブレット > スマートウォッチ': [
   ('Apple Watch Series 9 41mm ピンク', 'like_new', 38000, 'balanced', {'brand':'Apple','model':'Apple Watch Series 9','color':'ピンク'}),
   ('Apple Watch 用 スポーツバンド 45mm 黒（バンドのみ）', 'good', 800, 'quick', {'brand':'Apple','model':'スポーツバンド 45mm','color':'黒'}),
   ('Galaxy Watch5 44mm', 'good', 15000, 'balanced', {'brand':'Samsung','model':'Galaxy Watch5'}),
   ('Garmin vivoactive 5', 'good', 22000, 'balanced', {'brand':'Garmin','model':'vivoactive 5'}),
 ],
 E+'スマホ周辺機器・充電器 > 充電器': [
   ('Anker 3-in-1 Cube with MagSafe', 'good', 9000, 'balanced', {'brand':'Anker','model':'3-in-1 Cube with MagSafe','max_output_w':'15','ports':'ワイヤレス×3'}),
   ('Apple 35W デュアルUSB-Cポート電源アダプタ', 'like_new', 3500, 'balanced', {'brand':'Apple','model':'35W デュアル','max_output_w':'35','ports':'USB-C×2'}),
   ('USB-A 急速充電器 18W', 'fair', 300, 'quick', {'brand':'エレコム','max_output_w':'18','ports':'USB-A×1'}),
   ('Anker Prime 充電器 100W', 'good', 6000, 'balanced', {'brand':'Anker','model':'Prime 100W','max_output_w':'100','ports':'USB-C×2・USB-A×1'}),
 ],
 E+'スマホ周辺機器・充電器 > モバイルバッテリー': [
   ('Anker Nano Power Bank（USB-C一体型）', 'like_new', 2500, 'quick', {'brand':'Anker','model':'Nano Power Bank','capacity_mah':'5000','max_output_w':'22.5','ports':'USB-C（本体一体）'}),
   ('モバイルバッテリー 20000mAh 大容量', 'good', 2000, 'quick', {'brand':'cheero','capacity_mah':'20000','max_output_w':'18','ports':'USB-C×1・USB-A×2'}),
   ('ポータブル電源 300Wh', 'good', 15000, 'balanced', {'brand':'Jackery','model':'ポータブル電源 300','max_output_w':'300','ports':'AC×2・USB-C×2・USB-A×1'}),
 ],
 E+'スマホ周辺機器・充電器 > ケーブル・アダプタ': [
   ('USB-C to Lightning ケーブル 2m 白', 'good', 600, 'quick', {'brand':'Apple','ports':'USB-C to Lightning','color':'白'}),
   ('Lightning - 3.5mm ヘッドフォンジャックアダプタ', 'good', 500, 'quick', {'brand':'Apple','ports':'Lightning to 3.5mm'}),
   ('USB-C 延長ケーブル 編み込み 3本セット', 'new', 700, 'quick', {'brand':'UGREEN','ports':'USB-C to USB-C'}),
 ],
 E+'スマホ周辺機器・充電器 > スマホケース・保護フィルム': [
   ('iPhone 15 用 手帳型ケース 赤', 'like_new', 800, 'quick', {'model':'iPhone 15 用','color':'赤'}),
   ('iPhone 12 用 ショルダーストラップつきケース', 'good', 900, 'quick', {'model':'iPhone 12 用','color':'ベージュ'}),
   ('iPad（第9世代）用 キーボードつきカバー', 'good', 1800, 'quick', {'model':'iPad 第9世代 用','color':'黒'}),
 ],
 E+'オーディオ > イヤホン': [
   ('AirPods Pro（第2世代）右耳のみ', 'good', 5000, 'quick', {'brand':'Apple','model':'AirPods Pro 第2世代（右耳のみ）','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('AirPods（第2世代）', 'fair', 4000, 'quick', {'brand':'Apple','model':'AirPods 第2世代','connection':'Bluetooth','noise_cancelling':'なし'}),
   ('Sony WF-1000XM5 ブラック', 'like_new', 22000, 'balanced', {'brand':'Sony','model':'WF-1000XM5','connection':'Bluetooth','noise_cancelling':'あり','color':'黒'}),
   ('Bose QuietComfort Earbuds II', 'good', 14000, 'balanced', {'brand':'Bose','model':'QuietComfort Earbuds II','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('Nothing Ear (2)', 'good', 9000, 'balanced', {'brand':'Nothing','model':'Ear (2)','connection':'Bluetooth','noise_cancelling':'あり'}),
   ('ゲーミングイヤホン 有線 マイクつき', 'good', 1200, 'quick', {'brand':'Razer','model':'Hammerhead','connection':'有線（3.5mm）','noise_cancelling':'なし'}),
 ],
 E+'オーディオ > ヘッドホン': [
   ('Sony WH-1000XM3 シルバー', 'fair', 8000, 'quick', {'brand':'Sony','model':'WH-1000XM3','connection':'Bluetooth・有線','noise_cancelling':'あり','color':'シルバー'}),
   ('Beats Solo3 Wireless レッド', 'good', 8000, 'balanced', {'brand':'Beats','model':'Solo3 Wireless','connection':'Bluetooth・有線','noise_cancelling':'なし','color':'赤'}),
   ('ゲーミングヘッドセット マイクつき', 'good', 3000, 'quick', {'brand':'Logicool','model':'G435','connection':'無線（USBレシーバー）・Bluetooth','noise_cancelling':'なし'}),
   ('Bose QuietComfort Ultra Headphones ホワイトスモーク', 'like_new', 35000, 'firm', {'brand':'Bose','model':'QuietComfort Ultra Headphones','connection':'Bluetooth・有線','noise_cancelling':'あり','color':'白'}),
 ],
 E+'オーディオ > スピーカー': [
   ('JBL GO 3 ブルー', 'good', 2000, 'quick', {'brand':'JBL','model':'GO 3','connection':'Bluetooth','color':'青'}),
   ('Sony SRS-XB13 防水スピーカー', 'good', 3000, 'quick', {'brand':'Sony','model':'SRS-XB13','connection':'Bluetooth'}),
   ('PCスピーカー 2.0ch', 'good', 1200, 'quick', {'brand':'Creative','model':'Pebble','connection':'USB・3.5mm'}),
   ('Bose Smart Soundbar 600', 'good', 35000, 'balanced', {'brand':'Bose','model':'Smart Soundbar 600','connection':'HDMI・Wi-Fi・Bluetooth'}),
 ],
 E+'カメラ > デジタル一眼': [
   ('Canon EOS 80D ボディ', 'good', 40000, 'balanced', {'brand':'Canon','model':'EOS 80D','lens_included':'なし','sensor_size':'APS-C'}),
   ('Nikon D750 ボディ', 'fair', 55000, 'balanced', {'brand':'Nikon','model':'D750','lens_included':'なし','sensor_size':'フルサイズ'}),
   ('PENTAX K-70 レンズキット', 'good', 45000, 'balanced', {'brand':'PENTAX','model':'K-70','lens_included':'あり（18-55mm）','sensor_size':'APS-C'}),
 ],
 E+'カメラ > ミラーレス一眼': [
   ('Canon EOS R10 レンズキット', 'like_new', 95000, 'firm', {'brand':'Canon','model':'EOS R10','lens_included':'あり（18-45mm）','sensor_size':'APS-C'}),
   ('Nikon Z fc レンズキット シルバー', 'good', 85000, 'balanced', {'brand':'Nikon','model':'Z fc','lens_included':'あり（16-50mm）','sensor_size':'APS-C'}),
   ('Sony α6000 ボディ', 'fair', 28000, 'quick', {'brand':'Sony','model':'α6000','lens_included':'なし','sensor_size':'APS-C'}),
 ],
 E+'カメラ > コンパクトデジタルカメラ': [
   ('FUJIFILM X100V シルバー', 'good', 160000, 'firm', {'brand':'FUJIFILM','model':'X100V','sensor_size':'APS-C'}),
   ('Nikon COOLPIX W150 防水 ブルー', 'good', 12000, 'quick', {'brand':'Nikon','model':'COOLPIX W150','sensor_size':'1/3.1型'}),
   ('Panasonic LUMIX TZ95', 'good', 22000, 'balanced', {'brand':'Panasonic','model':'DC-TZ95','sensor_size':'1/2.3型'}),
 ],
 E+'カメラ > レンズ': [
   ('Sony FE 50mm F1.8', 'good', 15000, 'balanced', {'brand':'Sony','model':'SEL50F18F'}),
   ('Canon EF-S 55-250mm 望遠ズーム', 'good', 12000, 'balanced', {'brand':'Canon','model':'EF-S55-250mm F4-5.6 IS STM'}),
   ('Nikon AF-S DX 35mm f/1.8G', 'fair', 8000, 'quick', {'brand':'Nikon','model':'AF-S DX NIKKOR 35mm f/1.8G'}),
 ],
 E+'カメラ > アクションカメラ': [
   ('DJI Osmo Action 4', 'like_new', 35000, 'balanced', {'brand':'DJI','model':'Osmo Action 4'}),
   ('GoPro 用 アクセサリーセット（マウント・自撮り棒）', 'good', 1500, 'quick', {'brand':'汎用','model':'GoPro 用アクセサリー'}),
 ],
 E+'PC・周辺機器 > ノートPC': [
   ('MacBook Air M2 15インチ スターライト 512GB', 'like_new', 140000, 'firm', {'brand':'Apple','model':'MacBook Air M2 15インチ','storage_gb':'512','color':'スターライト'}),
   ('ThinkPad X1 Carbon Gen 9 512GB', 'good', 65000, 'balanced', {'brand':'Lenovo','model':'ThinkPad X1 Carbon Gen 9','storage_gb':'512'}),
   ('ゲーミングノートPC RTX 3060 15.6インチ', 'good', 85000, 'balanced', {'brand':'ASUS','model':'TUF Gaming F15','storage_gb':'512'}),
   ('dynabook ノートPC 2017年 HDD 1TB', 'poor', 5000, 'quick', {'brand':'dynabook','model':'T55','storage_gb':'1000'}),
 ],
 E+'PC・周辺機器 > デスクトップPC': [
   ('Mac mini M2 512GB', 'like_new', 75000, 'balanced', {'brand':'Apple','model':'Mac mini M2','storage_gb':'512'}),
   ('ゲーミングPC Ryzen 5 RTX 3060', 'good', 80000, 'balanced', {'brand':'自作','model':'Ryzen 5 5600・RTX 3060','storage_gb':'1000'}),
 ],
 E+'PC・周辺機器 > モニター': [
   ('ゲーミングモニター 27インチ 165Hz', 'good', 20000, 'balanced', {'brand':'ASUS','model':'VG27AQ','dimensions':'27インチ'}),
   ('EIZO FlexScan 24インチ', 'good', 18000, 'balanced', {'brand':'EIZO','model':'EV2460','dimensions':'24インチ'}),
   ('ウルトラワイドモニター 34インチ 曲面', 'good', 30000, 'balanced', {'brand':'LG','model':'34WP65C-B','dimensions':'34インチ'}),
 ],
 E+'PC・周辺機器 > キーボード': [
   ('Apple Magic Keyboard（Touch ID・テンキーつき）', 'like_new', 12000, 'balanced', {'brand':'Apple','model':'Magic Keyboard Touch ID テンキー','connection':'Bluetooth・USB-C'}),
   ('Logicool G PRO X ゲーミングキーボード', 'good', 7000, 'balanced', {'brand':'Logicool','model':'G PRO X','connection':'有線（USB）'}),
   ('REALFORCE R3 テンキーレス', 'good', 15000, 'balanced', {'brand':'東プレ','model':'REALFORCE R3','connection':'Bluetooth・USB'}),
 ],
 E+'PC・周辺機器 > マウス': [
   ('Logicool G PRO X SUPERLIGHT ホワイト', 'good', 8000, 'balanced', {'brand':'Logicool','model':'G PRO X SUPERLIGHT','connection':'無線（USBレシーバー）','color':'白'}),
   ('Apple Magic Trackpad ブラック', 'good', 9000, 'balanced', {'brand':'Apple','model':'Magic Trackpad','connection':'Bluetooth','color':'黒'}),
   ('静音 ワイヤレスマウス ピンク', 'like_new', 600, 'quick', {'brand':'エレコム','connection':'無線（USBレシーバー）','color':'ピンク'}),
 ],
 E+'PC・周辺機器 > その他の周辺機器': [
   ('外付けHDD 4TB', 'good', 5000, 'quick', {'brand':'BUFFALO','connection':'USB','device_type':'外付けHDD'}),
   ('USBマイク Blue Yeti', 'good', 7000, 'balanced', {'brand':'Logicool','model':'Blue Yeti','connection':'USB','device_type':'マイク'}),
   ('インクジェットプリンター 複合機', 'fair', 3000, 'quick', {'brand':'Canon','model':'PIXUS TS3330','connection':'Wi-Fi・USB','device_type':'プリンター'}),
 ],
 E+'生活家電 > キッチン家電': [
   ('デロンギ 全自動コーヒーマシン マグニフィカS', 'good', 25000, 'balanced', {'brand':"De'Longhi",'model':'マグニフィカS'}),
   ('ティファール 電気ケトル 1.2L 黒', 'good', 1200, 'quick', {'brand':'T-fal','model':'ジャスティン','color':'黒'}),
   ('バルミューダ 電気ケトル The Pot ホワイト', 'like_new', 6000, 'balanced', {'brand':'BALMUDA','model':'The Pot','color':'白'}),
   ('アイリスオーヤマ 電気圧力鍋 2.2L', 'good', 5000, 'quick', {'brand':'アイリスオーヤマ','model':'KPC-MA2'}),
   ('象印 炊飯器 5.5合 IH', 'fair', 3000, 'quick', {'brand':'象印','model':'NW-VE10'}),
 ],
 E+'生活家電 > 掃除機': [
   ('Dyson V12 Detect Slim', 'like_new', 45000, 'firm', {'brand':'Dyson','model':'V12 Detect Slim'}),
   ('紙パック式 キャニスター掃除機', 'good', 4000, 'quick', {'brand':'Panasonic','model':'MC-PK20G'}),
   ('ハンディクリーナー コードレス', 'good', 1500, 'quick', {'brand':'アイリスオーヤマ','model':'IC-H50'}),
 ],
 E+'生活家電 > 美容家電': [
   ('ReFa ビューテック ドライヤー', 'good', 18000, 'balanced', {'brand':'ReFa','model':'BEAUTECH DRYER'}),
   ('ブラウン 光脱毛器 シルク・エキスパート', 'good', 12000, 'balanced', {'brand':'BRAUN','model':'シルク・エキスパート'}),
   ('ヘアアイロン 32mm カール', 'fair', 800, 'quick', {'brand':'コイズミ','model':'KHR-1310'}),
 ],
 E+'生活家電 > 照明': [
   ('IKEA テーブルランプ 乳白ガラス', 'good', 1500, 'quick', {'brand':'IKEA','color':'白'}),
   ('LEDシーリングライト 6畳', 'good', 2500, 'quick', {'brand':'アイリスオーヤマ','color':'白'}),
   ('クリップライト 黒', 'good', 700, 'quick', {'brand':'山田照明','color':'黒'}),
 ],
 E+'生活家電 > その他の生活家電': [
   ('ダイキン 空気清浄機 MC55', 'good', 9000, 'balanced', {'brand':'ダイキン','model':'MC55'}),
   ('パナソニック 衣類スチーマー', 'good', 4000, 'quick', {'brand':'Panasonic','model':'NI-FS40A'}),
   ('オイルヒーター', 'good', 5000, 'quick', {'brand':'デロンギ','model':'ユニカルド'}),
   ('超音波 加湿器 卓上 USB', 'like_new', 800, 'quick', {'brand':'ニトリ','model':'卓上加湿器'}),
 ],
 G+'ゲーム > ゲーム機本体': [
   ('Nintendo Switch（バッテリー強化版）', 'fair', 18000, 'quick', {'brand':'Nintendo','model':'Switch バッテリー強化版','storage_gb':'32'}),
   ('PlayStation 5 デジタル・エディション', 'good', 40000, 'balanced', {'brand':'Sony','model':'PlayStation 5 デジタル・エディション','storage_gb':'825'}),
   ('ニンテンドー3DS LL', 'fair', 6000, 'quick', {'brand':'Nintendo','model':'3DS LL','storage_gb':''}),
 ],
 G+'ゲーム > ゲームソフト': [
   ('ポケットモンスター スカーレット', 'good', 3500, 'quick', {'platform':'Nintendo Switch'}),
   ('大乱闘スマッシュブラザーズ SPECIAL', 'good', 4000, 'quick', {'platform':'Nintendo Switch'}),
   ('ファイナルファンタジーVII リバース', 'good', 3500, 'quick', {'platform':'PlayStation 5'}),
   ('マインクラフト', 'good', 2500, 'quick', {'platform':'Nintendo Switch'}),
 ],
 G+'ゲーム > コントローラー・周辺機器': [
   ('Nintendo Switch 用 キャリングケース', 'good', 800, 'quick', {'brand':'HORI','platform':'Nintendo Switch'}),
   ('PS5 用 DualSense 充電スタンド', 'good', 1800, 'quick', {'brand':'Sony','platform':'PlayStation 5'}),
   ('Joy-Con（L）ネオンブルー 片方のみ', 'fair', 1200, 'quick', {'brand':'Nintendo','platform':'Nintendo Switch','connection':'Bluetooth'}),
 ],
 G+'おもちゃ > フィギュア': [
   ('figma 可動フィギュア', 'like_new', 4000, 'balanced', {'brand':'マックスファクトリー'}),
   ('食玩 ミニチュア フード フィギュア 8種セット', 'good', 800, 'quick', {'brand':'リーメント'}),
   ('ソフビ 怪獣 フィギュア', 'good', 1200, 'quick', {'brand':'バンダイ'}),
 ],
 G+'おもちゃ > プラモデル': [
   ('タミヤ 1/24 スポーツカー 未組立', 'new', 2500, 'quick', {'brand':'タミヤ','age':'10歳以上'}),
   ('ロボット プラモデル 組立済み', 'good', 2000, 'balanced', {'age':'15歳以上'}),
   ('戦艦 プラモデル 1/700 未組立', 'new', 1500, 'quick', {'brand':'アオシマ','age':'14歳以上'}),
 ],
 G+'おもちゃ > ぬいぐるみ': [
   ('ペンギンのぬいぐるみ 25cm', 'good', 700, 'quick', {'brand':'不明'}),
   ('うさぎのぬいぐるみ 白', 'like_new', 900, 'quick', {'brand':'ジェリーキャット'}),
 ],
 G+'おもちゃ > ボードゲーム・カードゲーム': [
   ('オセロ', 'good', 800, 'quick', {'brand':'メガハウス','age':'6歳以上'}),
   ('チェス 木製', 'good', 1500, 'quick', {'age':'6歳以上'}),
   ('トランプ 2セット', 'good', 200, 'quick', {'brand':'任天堂','age':'6歳以上'}),
 ],
 G+'おもちゃ > その他のおもちゃ': [
   ('けん玉 競技用', 'good', 800, 'quick', {'brand':'山形工房','age':'6歳以上'}),
   ('ジグソーパズル 1000ピース 風景', 'good', 800, 'quick', {'brand':'エポック社','age':'12歳以上'}),
   ('トミカ 10台セット', 'good', 1500, 'quick', {'brand':'タカラトミー','age':'3歳以上'}),
 ],
 B+'本 > 小説': [
   ('こころ', 'fair', 200, 'quick', {}),
   ('ハリー・ポッターと賢者の石', 'good', 400, 'quick', {}),
   ('星の王子さま', 'good', 300, 'quick', {}),
   ('ミステリー小説 文庫 5冊セット', 'good', 800, 'quick', {}),
   ('成瀬は天下を取りにいく', 'like_new', 900, 'quick', {}),
 ],
 B+'本 > 漫画': [
   ('呪術廻戦 1〜20巻', 'good', 4000, 'quick', {}),
   ('ちはやふる 全50巻', 'fair', 6000, 'balanced', {}),
   ('ドラえもん 1〜10巻', 'fair', 1000, 'quick', {}),
   ('チェンソーマン 1〜11巻', 'good', 2500, 'quick', {}),
 ],
 B+'本 > 実用書・ビジネス書': [
   ('FACTFULNESS', 'good', 900, 'quick', {}),
   ('サピエンス全史 上下セット', 'good', 1500, 'quick', {}),
   ('はじめての家計簿・お金の本', 'good', 400, 'quick', {}),
   ('作りおきおかず レシピ本', 'good', 400, 'quick', {}),
 ],
 B+'本 > 参考書・教科書': [
   ('統計学入門（基礎統計学I）', 'good', 1500, 'quick', {}),
   ('Java 入門 教科書', 'fair', 800, 'quick', {}),
   ('簿記3級 テキスト＆問題集', 'good', 600, 'quick', {}),
 ],
 B+'本 > 絵本・児童書': [
   ('こどもの図鑑 恐竜', 'good', 800, 'quick', {}),
   ('100かいだてのいえ', 'good', 500, 'quick', {}),
   ('かいけつゾロリ 5冊セット', 'fair', 800, 'quick', {}),
 ],
 B+'本 > 雑誌': [
   ('料理雑誌 3冊セット', 'good', 400, 'quick', {}),
   ('ファッション雑誌 秋冬号', 'good', 300, 'quick', {}),
   ('キャンプ雑誌 2冊', 'good', 400, 'quick', {}),
 ],
 B+'音楽 > CD': [
   ('J-POP ヒット曲 オムニバス CD 2枚組', 'good', 500, 'quick', {}),
   ('映画サウンドトラック CD', 'good', 600, 'quick', {}),
   ('K-POP アルバム CD 未開封', 'new', 1500, 'quick', {}),
 ],
 B+'音楽 > レコード': [
   ('シティポップ EPレコード 7インチ', 'good', 1200, 'quick', {}),
   ('クラシック LPレコード 5枚セット', 'fair', 1500, 'quick', {}),
 ],
 B+'音楽 > 楽器': [
   ('YAMAHA サイレントギター', 'good', 30000, 'balanced', {'brand':'YAMAHA','model':'SLG200S'}),
   ('ROLAND 電子ドラム', 'good', 25000, 'balanced', {'brand':'Roland','model':'TD-1K'}),
   ('アルトサックス', 'fair', 35000, 'balanced', {'brand':'YAMAHA','model':'YAS-280'}),
 ],
 B+'映像 > DVD': [
   ('海外ドラマ DVD-BOX シーズン1', 'good', 1500, 'quick', {}),
   ('子ども向け アニメ DVD 3枚', 'good', 600, 'quick', {}),
   ('筋トレ・エクササイズ DVD', 'good', 500, 'quick', {}),
 ],
 B+'映像 > ブルーレイ': [
   ('ライブ ブルーレイ', 'good', 1500, 'quick', {}),
   ('洋画 ブルーレイ 3枚セット', 'good', 1000, 'quick', {}),
 ],
 F+'メンズ服 > トップス': wear('', [('ユニクロ エアリズム Tシャツ 3枚セット 白','UNIQLO','L','白','ポリエステル','good',600),('チャンピオン リバースウィーブ スウェット','Champion','M','紺','綿','good',3000),('リネンシャツ 長袖','無印良品','L','ベージュ','麻','good',1200),('ヒートテック タートルネック','UNIQLO','M','黒','ポリエステル','fair',300)], 0),
 F+'メンズ服 > アウター': wear('', [('ノースフェイス ヌプシジャケット','THE NORTH FACE','L','黒','ナイロン','good',20000),('MA-1 フライトジャケット','ALPHA INDUSTRIES','M','カーキ','ナイロン','good',5000),('デニムジャケット','Levi\'s','M','青','デニム','fair',3000)], 0),
 F+'メンズ服 > パンツ': wear('', [('カーゴパンツ','GU','L','カーキ','綿','good',800),('スウェットパンツ','Champion','M','グレー','綿','good',1200),('スラックス 黒','UNIQLO','W82','黒','ポリエステル','good',800)], 0),
 F+'メンズ服 > スーツ': wear('', [('ウール スーツ グレー 3ピース','SUIT SELECT','A5','グレー','ウール','good',8000),('礼服 ブラックスーツ','青山','AB6','黒','ウール','good',6000)], 0),
 F+'メンズ服 > その他のメンズ服': wear('', [('甚平','無印良品','L','紺','綿','good',800),('作務衣 上下','','L','紺','綿','good',1500)], 0),
 F+'レディース服 > トップス': wear('', [('ユニクロ ヒートテック 長袖 2枚','UNIQLO','M','白','ポリエステル','good',300),('オーバーサイズ パーカー','GU','L','ピンク','綿','good',800),('シアーシャツ','ZARA','S','緑','ポリエステル','like_new',1200)], 0),
 F+'レディース服 > アウター': wear('', [('ムートンコート','Mila Owen','F','ブラウン','合成皮革','good',5000),('ノースフェイス ダウンコート ロング','THE NORTH FACE','M','黒','ナイロン','good',15000),('デニムジャケット','GU','M','青','デニム','good',800)], 0),
 F+'レディース服 > ワンピース': wear('', [('ドレス パーティー 紺','TOCCA','M','紺','ポリエステル','good',4000),('ジャンパースカート デニム','earth music&ecology','F','青','デニム','fair',600)], 0),
 F+'レディース服 > スカート': wear('', [('タイトスカート 黒','UNIQLO','M','黒','ポリエステル','good',600),('チュールスカート ロング','SNIDEL','F','ベージュ','ポリエステル','good',2000),('チェック柄 ミニスカート','GU','S','赤','ポリエステル','good',500)], 0),
 F+'レディース服 > パンツ': wear('', [('スキニーデニム','UNIQLO','W25','黒','デニム','good',600),('センタープレス パンツ ベージュ','UNITED ARROWS','38','ベージュ','ポリエステル','good',2500),('リネン イージーパンツ','無印良品','L','白','麻','good',800)], 0),
 F+'レディース服 > その他のレディース服': wear('', [('浴衣 帯つき','','F','紺','綿','good',2500),('ルームウェア もこもこ 上下','ジェラートピケ','F','白','ポリエステル','like_new',2500)], 0),
 F+'靴 > スニーカー': wear('', [('ナイキ ダンク ロー パンダ','NIKE','27.5cm','白','レザー','good',8000),('アシックス ゲルカヤノ','ASICS','28cm','青','合成繊維','fair',2000),('ニューバランス 530','New Balance','26cm','白','合成繊維','like_new',6000),('アディダス サンバ','adidas','26.5cm','黒','レザー','good',7000),('プーマ スウェード','PUMA','23.5cm','赤','スエード','good',2500)], 0),
 F+'靴 > 革靴': wear('', [('ローファー 黒 レディース','HARUTA','23.5cm','黒','牛革','good',2500),('ビジネスシューズ 合成皮革 26.5cm','テクシーリュクス','26.5cm','黒','合成皮革','fair',1000)], 0),
 F+'靴 > ブーツ': wear('', [('ドクターマーチン 8ホール','Dr.Martens','UK8','黒','レザー','good',10000),('レディース ロングブーツ','','23.5cm','黒','合成皮革','good',2500)], 0),
 F+'靴 > サンダル': wear('', [('ビーチサンダル','ハワイアナス','26cm','紺','ラバー','good',500),('スポーツサンダル','KEEN','27cm','黒','ナイロン','good',3500),('ストラップサンダル ヒール','','23cm','ベージュ','合成皮革','good',1000)], 0),
 F+'靴 > その他の靴': wear('', [('パンプス 黒 5cmヒール','ORiental TRaffic','23.5cm','黒','合成皮革','good',1500),('安全靴 スニーカータイプ','ミドリ安全','26cm','黒','合成繊維','good',2000)], 0),
 F+'バッグ > リュック': [
   ('パタゴニア アトム パック 18L', 'good', 4000, 'balanced', {'brand':'patagonia','capacity_l':'18','color':'灰','material':'ナイロン'}),
   ('ミニリュック 10L ベージュ', 'like_new', 1500, 'quick', {'capacity_l':'10','color':'ベージュ','material':'ポリエステル'}),
   ('登山リュック 40L', 'good', 6000, 'balanced', {'brand':'mont-bell','capacity_l':'40','color':'赤','material':'ナイロン'}),
   ('PCリュック 15.6インチ対応', 'fair', 1200, 'quick', {'brand':'エレコム','capacity_l':'22','color':'黒','material':'ポリエステル'}),
 ],
 F+'バッグ > ショルダーバッグ': [
   ('ノースフェイス ショルダーポーチ', 'good', 1500, 'quick', {'brand':'THE NORTH FACE','color':'黒','material':'ナイロン'}),
   ('ポシェット 赤', 'good', 800, 'quick', {'color':'赤','material':'合成皮革'}),
   ('メッセンジャーバッグ', 'good', 3000, 'quick', {'brand':'Manhattan Portage','color':'紺','material':'ナイロン'}),
 ],
 F+'バッグ > トートバッグ': [
   ('A4 レザートート 黒', 'good', 4000, 'balanced', {'color':'黒','material':'牛革'}),
   ('エコバッグ 折りたたみ 3個', 'good', 300, 'quick', {'color':'グレー','material':'ポリエステル'}),
   ('マリメッコ トートバッグ', 'good', 2500, 'quick', {'brand':'marimekko','color':'柄','material':'綿'}),
 ],
 F+'バッグ > ハンドバッグ': [
   ('ロンシャン ル・プリアージュ S', 'good', 4000, 'balanced', {'brand':'LONGCHAMP','color':'紺','material':'ナイロン'}),
   ('パーティーバッグ ゴールド', 'like_new', 1000, 'quick', {'color':'ゴールド','material':'合成皮革'}),
 ],
 F+'バッグ > その他のバッグ': [
   ('スーツケース 60L 3〜5泊', 'good', 7000, 'balanced', {'color':'白','material':'ポリカーボネート','capacity_l':'60'}),
   ('ガーメントバッグ', 'good', 1000, 'quick', {'color':'黒','material':'ナイロン'}),
 ],
 F+'財布・小物 > 財布': [
   ('ラウンドファスナー 長財布 ピンク', 'good', 1500, 'quick', {'color':'ピンク','material':'牛革'}),
   ('マネークリップ', 'good', 1000, 'quick', {'color':'黒','material':'牛革'}),
   ('コインケース 小さめ 赤', 'like_new', 600, 'quick', {'color':'赤','material':'牛革'}),
 ],
 F+'財布・小物 > 帽子': [
   ('麦わら帽子', 'good', 600, 'quick', {'color':'ベージュ','size':'フリー'}),
   ('ベレー帽', 'good', 600, 'quick', {'color':'黒','size':'フリー'}),
 ],
 F+'財布・小物 > ベルト': [
   ('リバーシブル ベルト', 'good', 800, 'quick', {'color':'黒・茶','material':'合成皮革'}),
   ('細ベルト レディース', 'good', 400, 'quick', {'color':'白','material':'牛革'}),
 ],
 F+'財布・小物 > その他の小物': [
   ('サングラス', 'good', 1500, 'quick', {'brand':'Ray-Ban','color':'黒'}),
   ('手袋 ニット スマホ対応', 'good', 300, 'quick', {'color':'グレー','material':'アクリル'}),
   ('ハンカチ 3枚セット', 'new', 400, 'quick', {'color':'柄','material':'綿'}),
 ],
 F+'時計・アクセサリー > 腕時計': [
   ('G-SHOCK GA-2100 カシオーク 黒', 'good', 6000, 'balanced', {'brand':'CASIO','model':'GA-2100','material':'樹脂'}),
   ('SEIKO ルキア レディース 白文字盤', 'good', 12000, 'balanced', {'brand':'SEIKO','model':'ルキア','material':'ステンレス'}),
   ('CASIO データバンク 電卓つき', 'good', 2000, 'quick', {'brand':'CASIO','model':'DBC-32','material':'樹脂'}),
   ('CITIZEN アテッサ 電波ソーラー 黒文字盤', 'fair', 15000, 'balanced', {'brand':'CITIZEN','model':'アテッサ','material':'チタン'}),
 ],
 F+'時計・アクセサリー > アクセサリー': [
   ('ゴールド リング 細身', 'good', 1500, 'quick', {'material':'K10'}),
   ('イヤリング パール', 'like_new', 600, 'quick', {'material':'樹脂パール'}),
   ('メンズ シルバーリング', 'good', 2000, 'quick', {'material':'シルバー925'}),
 ],
 C+' > スキンケア': [
   ('乳液 未開封', 'new', 900, 'quick', {'brand':'キュレル'}),
   ('クレンジングバーム 未開封', 'new', 1200, 'quick', {'brand':'DUO'}),
   ('メンズ オールインワンジェル 未開封', 'new', 800, 'quick', {'brand':'バルクオム'}),
 ],
 C+' > メイク': [
   ('アイブロウペンシル 未使用', 'new', 600, 'quick', {'brand':'ケイト','color':'ブラウン'}),
   ('クッションファンデーション', 'like_new', 1500, 'quick', {'brand':'MISSHA','color':'ナチュラル'}),
   ('メイクブラシ 5本セット', 'good', 800, 'quick', {'color':'黒'}),
 ],
 C+' > 香水': [
   ('ディオール ソヴァージュ オードゥトワレ 60ml', 'good', 6000, 'balanced', {'brand':'Dior'}),
   ('練り香水', 'like_new', 600, 'quick', {'brand':'SHIRO'}),
   ('ブルガリ プールオム 30ml', 'good', 2500, 'quick', {'brand':'BVLGARI'}),
 ],
 C+' > ヘアケア': [
   ('ヘアワックス 未開封', 'new', 600, 'quick', {'brand':'ナカノ'}),
   ('ヘアミスト 未開封', 'new', 800, 'quick', {'brand':'エッセンシャル'}),
   ('タングルティーザー', 'like_new', 800, 'quick', {'brand':'TANGLE TEEZER'}),
 ],
 I+'家具 > 机・テーブル': [
   ('ダイニングテーブル 4人用', 'good', 6000, 'balanced', {'dimensions':'幅135×奥行80cm','color':'ブラウン','material':'木'}),
   ('折りたたみテーブル 白', 'good', 800, 'quick', {'dimensions':'幅60×奥行40cm','color':'白','material':'メラミン'}),
   ('サイドテーブル 丸', 'good', 1200, 'quick', {'dimensions':'直径40cm','color':'黒','material':'スチール'}),
 ],
 I+'家具 > 椅子': [
   ('スツール 木製', 'good', 800, 'quick', {'color':'ナチュラル','material':'木'}),
   ('座椅子 リクライニング', 'good', 1500, 'quick', {'brand':'ニトリ','color':'グレー','material':'ファブリック'}),
   ('ハーマンミラー アーロンチェア Bサイズ', 'good', 60000, 'firm', {'brand':'Herman Miller','color':'黒','material':'メッシュ'}),
 ],
 I+'家具 > 収納': [
   ('本棚 幅60cm 5段', 'good', 2000, 'quick', {'dimensions':'幅60×高さ180cm','color':'ブラウン'}),
   ('チェスト 4段', 'good', 4000, 'quick', {'dimensions':'幅80×高さ100cm','color':'白'}),
   ('スリム 隙間収納ワゴン', 'good', 800, 'quick', {'dimensions':'幅15×高さ80cm','color':'白'}),
 ],
 I+'家具 > ベッド・寝具': [
   ('すのこベッド シングル', 'good', 4000, 'quick', {'dimensions':'シングル','color':'ナチュラル','material':'木'}),
   ('ニトリ Nウォーム 敷きパッド シングル', 'good', 600, 'quick', {'brand':'ニトリ','dimensions':'シングル','color':'グレー','material':'ポリエステル'}),
   ('羽毛布団 ダブル', 'fair', 3000, 'quick', {'dimensions':'ダブル','color':'白','material':'ダウン'}),
 ],
 I+'家具 > その他の家具': [
   ('テレビ台 幅120cm', 'good', 3000, 'quick', {'dimensions':'幅120cm','color':'ブラウン'}),
   ('玄関ベンチ 収納つき', 'good', 1500, 'quick', {'color':'白'}),
 ],
 I+'キッチン・食器 > 食器': [
   ('北欧柄 プレート 4枚', 'good', 1200, 'quick', {'brand':'ARABIA','material':'陶器'}),
   ('ガラスのコップ 6個', 'good', 400, 'quick', {'material':'ガラス'}),
   ('漆塗り 汁椀 2客', 'like_new', 1500, 'quick', {'material':'木'}),
 ],
 I+'キッチン・食器 > 調理器具': [
   ('ひのき まな板', 'good', 800, 'quick', {'material':'木'}),
   ('鉄のフライパン 26cm', 'good', 2000, 'quick', {'brand':'リバーライト','material':'鉄'}),
   ('ホーロー やかん', 'good', 1500, 'quick', {'brand':'野田琺瑯','material':'ホーロー'}),
 ],
 I+'キッチン・食器 > その他のキッチン用品': [
   ('タンブラー 真空断熱 500ml', 'good', 800, 'quick', {'brand':'サーモス','material':'ステンレス'}),
   ('コーヒーミル 手挽き', 'good', 1500, 'quick', {'brand':'ハリオ','material':'セラミック'}),
   ('キッチンスケール デジタル', 'good', 500, 'quick', {'brand':'タニタ','material':'プラスチック'}),
 ],
 I+'日用品・雑貨 > 文房具': [
   ('ユニ クルトガ シャープペン', 'like_new', 300, 'quick', {'brand':'uni','color':'白'}),
   ('ペンケース 革', 'good', 800, 'quick', {'color':'茶'}),
   ('ラベルライター テプラ', 'good', 2000, 'quick', {'brand':'キングジム','color':'白'}),
   ('ぺんてる 筆ペン 2本', 'new', 300, 'quick', {'brand':'ぺんてる','color':'黒'}),
 ],
 I+'日用品・雑貨 > インテリア雑貨': [
   ('クッションカバー 2枚', 'good', 500, 'quick', {'color':'ベージュ'}),
   ('ラグ 140×200cm', 'good', 2000, 'quick', {'brand':'ニトリ','color':'グレー'}),
   ('置き時計 デジタル', 'good', 800, 'quick', {'brand':'セイコー','color':'白'}),
 ],
 I+'日用品・雑貨 > その他の日用品': [
   ('晴雨兼用 日傘', 'good', 1000, 'quick', {'brand':'サンバリア','color':'黒'}),
   ('バスタオル 2枚', 'like_new', 600, 'quick', {'brand':'今治タオル','color':'グレー'}),
   ('ビニール傘 大きめ 70cm', 'good', 200, 'quick', {'color':'透明'}),
 ],
 S+'スポーツ > トレーニング用品': [
   ('ケトルベル 8kg', 'good', 1500, 'quick', {'brand':'IROTEC','size':'8kg'}),
   ('プッシュアップバー', 'good', 400, 'quick', {'brand':'不明','size':'フリー'}),
   ('フォームローラー', 'good', 800, 'quick', {'brand':'TRIGGERPOINT','size':'33cm'}),
 ],
 S+'スポーツ > 球技': [
   ('バレーボール 5号', 'good', 1200, 'quick', {'brand':'MIKASA','size':'5号'}),
   ('フットサルボール 4号', 'good', 1000, 'quick', {'brand':'molten','size':'4号'}),
   ('硬式テニスボール 4球', 'new', 600, 'quick', {'brand':'DUNLOP'}),
 ],
 S+'スポーツ > ゴルフ': [
   ('パター', 'good', 3000, 'quick', {'brand':'ODYSSEY'}),
   ('キャディバッグ 9型', 'good', 5000, 'balanced', {'brand':'TaylorMade'}),
   ('ゴルフシューズ 26cm', 'good', 3000, 'quick', {'brand':'FootJoy','size':'26cm'}),
 ],
 S+'スポーツ > ウェア': [
   ('サッカーユニフォーム レプリカ', 'good', 2500, 'quick', {'brand':'adidas','size':'M','color':'赤'}),
   ('ラッシュガード 長袖', 'good', 1000, 'quick', {'brand':'ROXY','size':'L','color':'黒'}),
   ('スキーウェア 上下', 'good', 5000, 'balanced', {'brand':'PHENIX','size':'M','color':'青'}),
 ],
 S+'スポーツ > その他のスポーツ用品': [
   ('スケートボード コンプリート', 'good', 3000, 'quick', {'brand':'不明','size':'8インチ'}),
   ('縄跳び', 'good', 200, 'quick', {'brand':'アシックス'}),
   ('スキー板 ビンディングつき 160cm', 'fair', 5000, 'quick', {'brand':'SALOMON','size':'160cm'}),
 ],
 S+'アウトドア > キャンプ用品': [
   ('ワンポールテント 4人用', 'good', 9000, 'balanced', {'brand':'DOD'}),
   ('シングルバーナー', 'good', 3000, 'quick', {'brand':'SOTO'}),
   ('メスティン', 'like_new', 1000, 'quick', {'brand':'トランギア'}),
   ('ハンモック 自立式', 'good', 4000, 'quick', {'brand':'不明'}),
 ],
 S+'アウトドア > 釣り具': [
   ('ベイトリール', 'good', 6000, 'balanced', {'brand':'DAIWA'}),
   ('ルアーセット 20個', 'good', 1500, 'quick', {'brand':'不明'}),
   ('磯竿 5.3m', 'fair', 2500, 'quick', {'brand':'SHIMANO'}),
 ],
 S+'アウトドア > 自転車': [
   ('ロードバイク 105', 'good', 50000, 'balanced', {'brand':'GIANT','size':'S','color':'青'}),
   ('電動アシスト自転車 26インチ', 'fair', 30000, 'balanced', {'brand':'パナソニック','size':'26インチ','color':'白'}),
 ],
 S+'アウトドア > その他のアウトドア用品': [
   ('サングラス スポーツ用', 'good', 2000, 'quick', {'brand':'SWANS'}),
   ('トレッキングポール 2本', 'good', 2500, 'quick', {'brand':'Black Diamond'}),
   ('水筒 1L ボトル', 'good', 800, 'quick', {'brand':'ナルゲン'}),
 ],
 'その他': [
   ('ポストカード 10枚セット', 'new', 300, 'quick', {'color':'カラフル'}),
   ('ガチャガチャ カプセル トイ まとめ', 'good', 400, 'quick', {'color':'カラフル'}),
   ('御朱印帳 未使用', 'new', 800, 'quick', {'color':'紺'}),
 ],
}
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
assert set(MORE) | set(MORE2) <= {path for path, _, _ in D}, (set(MORE) | set(MORE2)) - {path for path, _, _ in D}
for path, its, (text, summary, maxp) in D:
    for n,cond,minp,style,attrs in its + MORE.get(path, []) + MORE2.get(path, []):
        it={'category':path,'name':n,'condition':cond,'description':'デモ用の相手役の出品です。','style':style,'attributes':{k:v for k,v in attrs.items() if v}}
        if minp: it['min_price']=minp
        it['attributes'].setdefault('damage','目立った傷なし' if cond in ('new','like_new','good') else '使用感あり')
        it['attributes'].setdefault('accessories','なし')
        NTH[(path,n)]=NTH.get((path,n),0)+1  # 同じ分類・同じ名前の出品は、何番目かで写真を分ける
        if (path,n,NTH[(path,n)]) in IMG: it['image']=IMG[(path,n,NTH[(path,n)])]
        t=TEXT.get((path,n,NTH[(path,n)]))
        if t:
            # 説明に金額は書かない（「これ以上なら売る」金額が交渉の相手に漏れないように）
            assert not re.search(r'[0-9０-９]+\s*円|万円|値下げ|送料', t['description']), (n, t['description'])
            it['description']=t['description']
            it['attributes'].update({k:v for k,v in t.get('attributes',{}).items() if v})
        items.append(it)
    intents.append({'category':path,'text':text,'summary':summary,'condition':'poor','max_price':maxp,'style':'quick','required':[],'preferred':[]})
for path,text,summary,maxp in MID:
    intents.append({'category':path,'text':text,'summary':summary,'condition':'poor','max_price':maxp,'style':'balanced','required':[],'preferred':[]})
seller={'email':'partner-seller@wanted.example','display_name':'テスト用の売り手','bio':'デモ用の相手役です。取引内容の確認は自動で行います。'}
buyer={'email':'partner-buyer@wanted.example','display_name':'テスト用の買い手','bio':'デモ用の相手役です。取引内容の確認は自動で行います。'}
json.dump({'seller':seller,'buyer':buyer,'items':items,'intents':intents}, open(sys.argv[1],'w'), ensure_ascii=False, indent=1)
print(len(items),'items',len(intents),'intents',len(D),'leaves covered')
