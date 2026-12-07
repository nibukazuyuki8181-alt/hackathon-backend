# デモ用の相手役の出品（seed_demo.json）に付ける商品写真を、Vertex AI の画像生成で作る。
# 写真はリポジトリに入れず、商品写真のバケットの seed/items/v1/ に置く。どの出品の写真かは scripts/seed_images.json に書く。
#
# 使い方（Pillow と gcloud が必要）:
#   1. 作る:        python3 scripts/gen_seed_images.py <GCPプロジェクト> <出力先のフォルダ> [--limit 805] [--models a,b] [--redo キー,キー]
#                   <出力先>/raw に元の画像、<出力先>/jpg に JPEG（正方形・1024px まで・200KB まで）ができ、scripts/seed_images.json を書き直す。
#                   もうある画像は作り直さない（--redo で指定したものだけ作り直す）。--limit を小さくすると、分類の代表から順にその件数だけ作る。写真なしにする出品は NO_PHOTO、名前を伏せて説明で作る出品は GENERIC に書く。
#   2. 置く:        gcloud storage cp --no-clobber <出力先>/jpg/*.jpg gs://<商品写真のバケット>/seed/items/v1/
#   3. データに書く: python3 scripts/gen_seed_demo.py internal/usecase/seed_demo.json
#   4. 入れ直す:    デプロイしてから POST /internal/seed
#
# 選び方: まず全分類から1件ずつ（その分類の最初の出品）、足りなければ出品の多い分類から2件目・3件目…と足す。
# 料金（2026-12 時点、1枚 1024px）: gemini-3.1-flash-lite-image・gemini-nano-banana-2.1 は約 $0.034、gemini-2.5-flash-image は約 $0.039、gemini-3.1-flash-image は約 $0.067。
# どのモデルもよく 429（混雑）を返すので、--models に並べた順に切りかえながら、間をあけてやり直す。
import base64, collections, hashlib, io, json, os, subprocess, sys, time, urllib.error, urllib.request
from concurrent.futures import ThreadPoolExecutor
from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OBJECT_PREFIX = 'seed/items/v1/'
MAX_SIDE, MAX_BYTES = 1024, 200_000

args = sys.argv[1:]
project, out = args[0], args[1]


def opt(name, default):
    return args[args.index(name) + 1] if name in args else default


limit = int(opt('--limit', '100000'))  # 省くと、全部の出品
models = opt('--models', 'gemini-3.1-flash-lite-image,gemini-2.5-flash-image').split(',')
redo = set(filter(None, opt('--redo', '').split(',')))
_token = {'value': '', 'at': 0.0}


def token():
    """gcloud のアクセストークン（1時間で切れるので、30分ごとに取り直す）。"""
    if time.time() - _token['at'] > 1800:
        _token['value'] = subprocess.check_output(['gcloud', 'auth', 'print-access-token']).decode().strip()
        _token['at'] = time.time()
    return _token['value']


token()
os.makedirs(f'{out}/raw', exist_ok=True)
os.makedirs(f'{out}/jpg', exist_ok=True)

SURFACES = ['a light wooden desk', 'a beige wooden floor', 'a white bed sheet', 'a grey carpet', 'a tatami mat', 'a plain white table', 'a dark wooden table']
COND = {'new': 'brand new, unused', 'like_new': 'almost unused, very clean', 'good': 'used but in good shape, light signs of use',
        'fair': 'clearly used, with some scuffs and wear', 'poor': 'heavily used and worn'}
# 表紙やパッケージに題名・絵がのる分類。実在の作品の絵や題名を出さない
PRINTED = ('本 >', '音楽 > CD', '音楽 > レコード', '映像 >', 'ゲームソフト', 'ボードゲーム')


# 写真なしのままにする出品（作り直しても実在のキャラクター・表紙が出るもの）
NO_PHOTO = {'ポケモン ピカチュウ ぬいぐるみ', 'はらぺこあおむし'}
# 商品名をそのまま渡すと実在のキャラクター・表紙・ロゴが出やすい出品は、名前のかわりにこの説明を渡す
GENERIC = {
    'あつまれ どうぶつの森': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: a simple abstract island landscape illustration',
    'ゼルダの伝説 ティアーズ オブ ザ キングダム': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: abstract green and gold shapes',
    'エルデンリング': 'a used video game software case (blue-edged plastic case for a home console game) with an invented cover: dark abstract golden shapes',
    'スプラトゥーン3': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: abstract colorful paint splashes',
    '一番くじ フィギュア': 'a small generic collectible figure of an original fantasy swordsman in a cloak (not from any existing series), standing on a round black base',
    'ガンプラ RG 未組立': 'an unassembled plastic model kit: a few plastic runners (sprues) of white, blue and grey robot parts in clear bags next to a plain cardboard box',
    'すみっコぐらし ぬいぐるみ': 'a small soft pastel-colored plush toy of an original generic round bear (not any existing character)',
    'ドブル': 'a small round tin can card game with a stack of round cards beside it, each card printed with simple invented symbols (shapes, stars, leaves)',
    'レゴ クラシック': 'a pile of generic colorful plastic building bricks in a clear plastic storage box (no brand marks on the studs)',
    'かがみの孤城': 'a used hardcover novel with an invented plain cover: an abstract illustration of a mirror shape in soft colors',
    'ノルウェイの森 上下セット': 'a set of two used paperback novels side by side, one with a plain red cover and one with a plain green cover',
    'SPY×FAMILY 1〜10巻': 'a neat stack of ten used manga paperback volumes seen from the spine side, spines in plain alternating colors with no text',
    '葬送のフリーレン 1〜11巻': 'a neat row of eleven used manga paperback volumes seen from the spine side, spines in plain pale colors with no text',
    'リーダブルコード': 'a used technical paperback book with an invented plain cover: simple abstract musical-note-like shapes on white',
    'TOEIC 公式問題集 9': 'a used large-format exam workbook with an invented plain two-color cover of simple geometric blocks',
    'ぐりとぐら': 'a used thin landscape-format picture book with an invented cover: simple abstract shapes in warm colors (no animals, no characters)',
    'Number 最新号': 'a used sports magazine with an invented cover: an abstract illustration of a stadium, no people',
    'アニメ ブルーレイ BOX': 'a used disc box set: a plain slipcase box holding several blue disc cases, cover with abstract shapes only',
    'ノースフェイス ロゴTシャツ': 'a used plain black cotton crew-neck T-shirt laid flat',
    'Echo Dot（第5世代）': 'a small spherical fabric-covered smart speaker with a flat base and a power cable',
    'PlayStation 5': 'a white-and-black tall curved home video game console standing upright',
    'PlayStation 4 500GB': 'a flat black angular home video game console with its power cable',
    'DualSense ワイヤレスコントローラー': 'a white-and-black wireless gamepad for a home video game console',
    'Joy-Con（L）/（R）': 'a pair of small detachable game controllers for a handheld console, one neon blue and one neon red',
    'Nintendo Switch Lite': ('a modern one-piece handheld game console in turquoise, wider than tall: a wide landscape screen in the middle, '
                             'a small stick and four arrow buttons on the left of the screen, a small stick and four round buttons on the right'),
    '解析入門 I': 'a used hardcover university mathematics textbook with an invented plain cover: a simple geometric line pattern on dark blue, no title',
    'OLYMPUS PEN E-PL9 レンズキット': 'a white retro-style compact mirrorless camera with a short zoom lens attached, with no markings at all',
    'Canon EOS M200 ボディ': 'a small black compact mirrorless camera body without a lens (black body cap on the mount), with no markings at all',
    'Anker Soundcore 2': 'a black rectangular portable Bluetooth speaker with a fabric-mesh front and rubber buttons on top, with no markings at all',
    # 12/6 に足した出品
    # 1回目の写真がおかしかったもの（画面が2枚重なる・形が違う など）
    'iMac 24インチ M1 ブルー 256GB': 'a single thin all-in-one desktop computer with a light blue aluminum stand and a light blue chin below a white-bezel screen (one screen only), on a desk, screen turned off',
    'iPad mini（第6世代）64GB': 'a small 8-inch tablet in space grey lying flat, screen side up and turned off, narrow even bezels and rounded corners, clearly taller than wide (portrait rectangle)',
    'レインポンチョ': 'a khaki hooded rain poncho without sleeves (a cape-like shape with snap buttons on the sides), laid flat',
    '授乳クッション': 'a large grey C-shaped nursing pillow for feeding a baby (a thick soft cushion about 60cm wide that wraps around the waist), lying flat',
    'ブラウン ハンドブレンダー': 'a white stick-type immersion hand blender with a stainless steel blending shaft, completely plain white handle with no lettering',
    'iPhone 14 128GB ミッドナイト': 'a used dark navy-black smartphone seen from the back: flat glass back with no logo, a square camera bump in the top-left corner holding exactly two lenses arranged diagonally',
    'iPhone 11 64GB ホワイト': 'a used white smartphone seen from the back: plain glossy white glass back with no logo at all, a square camera bump in the top-left corner holding two lenses stacked vertically',
    'チェキ instax mini 12': 'a small pastel mint-green instant film camera with a round lens barrel and a small flash, completely plain body with no lettering or logo anywhere',
    'ニューバランス 574 グレー': 'a used grey suede and mesh retro running sneaker with an off-white sole, the side panel plain with no letter or logo',
    'シャープ 加湿空気清浄機': 'a white floor-standing air purifier with humidifier, a slim tall box shape with a vent on top, completely plain front with no lettering',
    'iPhone 15 128GB ブルー': 'a light blue smartphone seen from the back: frosted pale blue glass back with no logo at all, a square camera bump in the top-left corner holding exactly two lenses arranged diagonally',
    'Kindle Paperwhite（第11世代）8GB': 'a black e-book reader with a matte e-ink screen showing a few grey blocks of blurred unreadable text lines, flat front bezel with no lettering or logo',
    # まとめ売り（「1つだけ写す」と言うと1つしか写らないので、何がいくつかを書く）
    'ベビー服 80cm 5枚セット': 'a set of five used baby clothes (size 80) neatly folded and stacked side by side: white and light blue bodysuits and tops, plain with no prints of characters',
    'スタイ 5枚セット': 'a set of five baby bibs in soft pastel colors laid out in a row, plain fabric with no characters',
    'LEDキャンドル 3個セット': 'a set of three white flameless LED pillar candles of different heights standing together',
    '衣装ケース 3個セット': 'three stacked translucent white plastic drawer-type clothes storage cases, standing on the floor of an ordinary room',
    'トレーニングチューブ 5本セット': 'a set of five rubber resistance exercise bands in different colors (yellow, red, green, blue, black) laid out side by side with a small drawstring pouch',
    '卓球ラケット 2本セット': 'two table tennis paddles (one red rubber side, one black rubber side) lying side by side with two white balls',
    'バドミントンラケット 2本セット': 'two badminton rackets lying side by side with a shuttlecock and a soft racket case',
    'ネイルポリッシュ 3色セット': 'three small glass nail polish bottles in red, beige and navy with plain caps, standing in a row, no labels',
    '動物フィギュア 野生動物セット': 'a set of five realistic plastic wild animal toy figures (elephant, giraffe, lion, zebra, rhino) standing in a row',
    'Nintendo Switch Sports': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: abstract sports balls and swooshes in bright colors',
    '桃太郎電鉄ワールド': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: an abstract world map with railway lines',
    'スーパーマリオブラザーズ ワンダー': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: abstract colorful flowers and stars',
    'リングフィット アドベンチャー': ('a ring-shaped fitness controller (a flexible black-and-grey ring about 30cm wide with two grips) next to a fabric leg strap '
                                    'and a thin plastic game case with an invented abstract cover'),
    'Xbox Series S 512GB': 'a compact matte white rectangular home video game console with a round black vent on one side, lying flat',
    'Xbox ワイヤレスコントローラー カーボンブラック': 'a matte black wireless gamepad with two offset thumbsticks, a direction pad and four round face buttons',
    'ホリ ワイヤレスホリパッド for Switch': 'a black wireless gamepad for a handheld game console, with two thumbsticks and four round face buttons',
    'UNO': 'a deck of colorful playing cards in red, yellow, green and blue with large plain numbers, fanned out beside a plain card box (invented design, no logo)',
    '人生ゲーム': 'a family board game laid out: a colorful folding board with a winding road path, a plastic spinner wheel, small plastic car pieces and play money (invented design, no text)',
    'ito（イト）': 'a small card game: a plain box and a fan of simple cards with large numbers and abstract colorful shapes (invented design, no title)',
    'アニア 恐竜 6体セット': 'six small plastic toy dinosaur figures of different kinds (a long-necked one, a horned one, a tyrannosaur, etc.) standing in a row',
    'タミヤ ミニ四駆 未組立': 'an unassembled small plastic 4WD toy racing car kit: plastic parts on runners, four wheels, a small motor and stickers sheet without text, next to a plain cardboard box',
    'プラレール ベーシックセット': 'a simple plastic toy train set: a blue three-car toy train and a small oval of blue plastic track pieces',
    'そして、バトンは渡された': 'a used Japanese paperback novel (bunko size) with an invented plain cover: a soft pastel illustration of a ribbon, no title text',
    '夜は短し歩けよ乙女': 'a used Japanese paperback novel (bunko size) with an invented plain cover: an abstract night street with paper lanterns, no title text',
    '君の膵臓をたべたい': 'a used Japanese paperback novel (bunko size) with an invented plain cover: abstract pale cherry blossom petals, no title text',
    '告白': 'a used Japanese paperback novel (bunko size) with an invented plain cover: a plain dark grey cover with a thin abstract line, no title text',
    '博士の愛した数式': 'a used Japanese paperback novel (bunko size) with an invented plain cover: soft abstract geometric shapes in warm colors, no title text',
    '容疑者Xの献身': 'a used Japanese paperback novel (bunko size) with an invented plain cover: an abstract dark blue pattern, no title text',
    '赤毛のアン': 'a used paperback novel (bunko size) with an invented plain cover: an abstract green field and a small house, no people, no title text',
    '鬼滅の刃 全23巻': 'a neat row of twenty-three used manga paperback volumes seen from the spine side, spines in plain dark green and black with no text',
    'SLAM DUNK 新装再編版 全20巻': 'a neat row of twenty used manga paperback volumes seen from the spine side, spines in plain red and white with no text',
    'よつばと! 1〜15巻': 'a neat row of fifteen used manga paperback volumes seen from the spine side, spines in plain pale green and white with no text',
    '宇宙兄弟 1〜20巻': 'a neat row of twenty used manga paperback volumes seen from the spine side, spines in plain navy blue and white with no text',
    '嫌われる勇気': 'a used paperback book with an invented plain cover: a simple abstract blue sky shape on white, no title text',
    '独習Python': 'a used thick technical paperback book with an invented plain cover: simple abstract blue and yellow blocks, no title text',
    'ひとり暮らしの自炊レシピ本': 'a used soft-cover recipe book lying flat, with an invented cover: a simple illustration of a bowl of rice and vegetables, no text',
    'はじめてのキャンプ入門': 'a used soft-cover outdoor guide book with an invented cover: a simple illustration of a small tent under trees, no people, no text',
    '英単語ターゲット1900': 'a used small vocabulary study book with an invented plain cover: a simple red and white geometric design, no text',
    '物理のエッセンス 力学・波動': 'a used thin exam study book with an invented plain cover: simple abstract wave lines on light blue, no text',
    'いないいないばあ': 'a used small square board-like picture book for babies with an invented cover: simple soft abstract shapes in warm colors (no animals, no characters)',
    'からすのパンやさん': 'a used picture book with an invented cover: a simple illustration of many small loaves of bread on a shelf, no animals, no characters',
    'おおきなかぶ': 'a used picture book with an invented cover: a simple illustration of a big white turnip in a field, no people, no characters',
    'エルマーのぼうけん': 'a used small hardcover children\'s book with an invented cover: a simple abstract illustration of an island and the sea, no characters',
    'Casa BRUTUS インテリア特集号': 'a used interior design magazine with an invented cover: a photo-like illustration of a bright empty living room with a chair, no text, no people',
    'クラシック CD ベートーヴェン 交響曲全集': 'a used CD box set: a slim cardboard box holding several CDs in paper sleeves, cover with an abstract gold pattern on dark red, no text',
    'ジャズ LPレコード': 'a used vinyl LP record with an invented plain jacket: a simple abstract blue and black design, the black record partly out of the sleeve, no text',
    'ヨガ・ストレッチ DVD': 'a used DVD case with an invented cover: a simple abstract illustration of a yoga mat and soft green shapes, no people, no text',
    '自然ドキュメンタリー ブルーレイ BOX': 'a used blu-ray disc box set: a slipcase holding several blue disc cases, cover with an abstract landscape of mountains and the ocean, no text',
    'ほぼ日手帳 2027 未使用': 'a new unused compact A6 planner notebook with a plain navy blue cloth cover, no text',
    # 12/7 に足した出品
    'ポケットモンスター スカーレット': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: an abstract red and orange landscape with simple shapes, no creatures',
    '大乱闘スマッシュブラザーズ SPECIAL': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: abstract bursts of light and colorful streaks, no characters',
    'ファイナルファンタジーVII リバース': 'a used video game software case (blue-edged plastic case for a home console game), the case slightly thick because it holds two discs, with an invented cover: abstract blue sky and clouds, no characters',
    'マインクラフト': 'a used video game software case (thin plastic case for a handheld console game) with an invented cover: an abstract landscape made of simple green and brown cubes',
    'PlayStation 5 デジタル・エディション': 'a slim white-and-black tall curved home video game console standing upright, without a disc slot',
    'ニンテンドー3DS LL': 'a used clamshell handheld game console in metallic blue, opened, with two screens (upper wide screen and lower touch screen), a small circle pad and four buttons',
    'Joy-Con（L）ネオンブルー 片方のみ': 'a single small detachable game controller in neon blue (the left one only) with a small stick and four arrow buttons, with a wrist strap attachment beside it',
    'Nintendo Switch（バッテリー強化版）': 'a used handheld game console with a wide screen in the middle and two detachable controllers attached on the sides, one neon blue and one neon red, with a black dock beside it',
    'Nintendo Switch 用 キャリングケース': 'a black hard-shell zip carrying case for a handheld game console, closed, with a small handle strap, no logo',
    'figma 可動フィギュア': 'a small poseable action figure of an original generic female adventurer in a simple outfit (not from any existing series), on a clear stand with a few spare hands beside it',
    'ロボット プラモデル 組立済み': 'an assembled plastic model kit of an original cute rounded toy robot in white and orange (egg-shaped body, two big round eyes, a small antenna, short stubby arms and legs; clearly not resembling any anime robot), standing on a small black stand',
    'ソフビ 怪獣 フィギュア': 'a soft vinyl toy figure of an original cute monster: a round purple body with one small horn, big friendly eyes, tiny wings and a short tail (clearly not resembling any existing monster), standing',
    'トミカ 10台セット': 'ten small die-cast toy cars of different kinds (sedans, a bus, a fire truck, a police car) lined up in two rows, no brand marks',
    '食玩 ミニチュア フード フィギュア 8種セット': 'a set of eight tiny miniature food and tableware figures (a bowl of noodles, sushi plate, small cake, teapot etc.) lined up',
    'ハリー・ポッターと賢者の石': 'a used hardcover novel with an invented plain cover: an abstract illustration of an old castle silhouette at night, no characters, no title text',
    '星の王子さま': 'a used small hardcover book with an invented plain cover: a simple pale blue sky with a few small stars, no characters, no title text',
    'こころ': 'a used Japanese paperback novel (bunko size) with an invented plain cover: a plain cream cover with a thin abstract line, no title text',
    'ミステリー小説 文庫 5冊セット': 'a stack of five used Japanese paperback novels (bunko size) with invented plain covers in dark colors, no title text',
    '成瀬は天下を取りにいく': 'a used hardcover novel with an invented plain cover: an abstract illustration of a lake and a small city skyline, no people, no title text',
    '呪術廻戦 1〜20巻': 'a neat row of twenty used manga paperback volumes seen from the spine side, spines in plain dark purple and black with no text',
    'ちはやふる 全50巻': 'two neat rows of fifty used manga paperback volumes seen from the spine side, spines in plain pink and white with no text',
    'ドラえもん 1〜10巻': 'a neat row of ten used small manga paperback volumes seen from the spine side, spines in plain light blue and white with no text, slightly faded',
    'チェンソーマン 1〜11巻': 'a neat row of eleven used manga paperback volumes seen from the spine side, spines in plain orange and black with no text',
    'かいけつゾロリ 5冊セット': 'a stack of five used small hardcover children\'s books with invented covers of simple abstract colorful shapes, no characters, no text',
    '100かいだてのいえ': 'a used tall portrait-format picture book with an invented cover: a simple illustration of a very tall narrow house, no characters, no text',
    'こどもの図鑑 恐竜': 'a used children\'s hardcover picture encyclopedia with an invented cover: a simple illustration of a dinosaur skeleton, no text',
    'FACTFULNESS': 'a used hardcover book with an invented plain cover: a simple abstract chart-like pattern of colored bars on white, no title text',
    'サピエンス全史 上下セット': 'a set of two used hardcover books side by side with invented plain covers: one plain white, one plain dark grey, each with a simple abstract mark, no title text',
    '統計学入門（基礎統計学I）': 'a used university textbook with an invented plain cover: a simple abstract bell curve line on light green, no text',
    'K-POP アルバム CD 未開封': 'a sealed new music album package: a square photobook-style box wrapped in clear shrink film, with an invented abstract pastel pattern cover, no text, no people',
    'ナイキ ダンク ロー パンダ': 'a used low-top basketball sneaker with white leather base and black leather overlays, white sole, completely plain side with no logo or swoosh',
    'アディダス サンバ': 'a used black leather low-profile indoor football style sneaker with a gum rubber sole and a suede toe, completely plain side with no stripes or logo',
    'プーマ スウェード': 'a used red suede low-top sneaker with a white sole, completely plain side with no logo or stripe',
    'ニューバランス 530': 'a used white and silver mesh retro running sneaker with a chunky white sole, the side panel plain with no letter or logo',
    'アシックス ゲルカヤノ': 'a used blue and white mesh running shoe with a thick cushioned sole, completely plain side with no logo or stripes',
    'Apple Watch 用 スポーツバンド 45mm 黒（バンドのみ）': 'a black silicone smartwatch strap (band only, no watch body), with its pin-and-tuck closure, lying flat',
    'GoPro 用 アクセサリーセット（マウント・自撮り棒）': 'a set of action camera accessories (no camera): a short telescopic selfie stick, a chest strap mount, a head strap, several small black plastic mounts and screws laid out',
    'AirPods Pro（第2世代）右耳のみ': 'a single white in-ear wireless earbud with a short stem (only the right one, no charging case)',
    'Nothing Ear (2)': 'a pair of white wireless earbuds with transparent stems showing internal parts, in a transparent square charging case, no text',
    'サッカーユニフォーム レプリカ': 'a used red football jersey with white trim laid flat, plain front with no badge, no sponsor and no number',
    'ポストカード 10枚セット': 'a set of ten postcards with invented simple illustrations of landscapes and flowers, fanned out, no text',
    'ガチャガチャ カプセル トイ まとめ': 'a pile of about ten round two-tone plastic capsule toy shells with small generic trinkets (tiny animal figures, small keychains) beside them, no characters',
    '御朱印帳 未使用': 'a new unused accordion-fold Japanese shrine stamp notebook with a plain navy brocade cloth cover, closed, no text',
    # 12/7 に足した出品で、1回目の写真がおかしかったもの（文字・ロゴが出た・形が違う・数が足りない など）
    'Canon EOS 80D ボディ': 'a used black DSLR camera body without a lens (black body cap on the mount), with no markings at all',
    'Mac mini M2 512GB': 'a very flat square silver aluminum small desktop computer (about 20cm square and only about 3.5cm tall, like a thin flat box), a few ports on the back, completely plain top with no logo',
    'タミヤ 1/24 スポーツカー 未組立': 'an unassembled 1/24 scale plastic sports car model kit: an open plain cardboard box showing a white plastic car body shell, plastic parts on runners, four rubber tires and a small decal sheet without text',
    'YAMAHA サイレントギター': 'a travel silent guitar with a slim solid center body and a detachable open wooden outline frame instead of a hollow body (no sound hole), natural wood color, lying on its side, no logo on the headstock',
    'パター': 'a used golf putter lying flat on its side: a long steel shaft with a black rubber grip and a plain silver blade-type putter head, the whole club visible, no markings',
    'PENTAX K-70 レンズキット': 'a used black DSLR camera with a standard zoom kit lens attached, compact rugged body with a pronounced grip, with no markings at all',
    'イヤリング パール': 'a pair of small white pearl clip-on earrings (non-pierced type, each pearl on a small gold screw-clip back), the two lying side by side',
    'トレッキングポール 2本': 'a pair of two silver aluminum telescopic trekking poles with black foam grips and wrist straps, lying side by side',
    'Canon EOS R10 レンズキット': 'a used compact black mirrorless camera with a short standard zoom kit lens attached, small grip and a built-in viewfinder hump, with no markings at all',
    'MacBook Air M2 15インチ スターライト 512GB': 'a thin pale champagne-gold (starlight color) 15-inch laptop, opened, showing a black keyboard and a large trackpad, screen turned off, flat squared edges, no logo anywhere, no letters on the keys',
    'オセロ': 'a classic reversi board game: a green 8x8 square board with round two-sided black-and-white discs, four discs placed in the center and the rest of the discs in a small pile beside the board',
    'Java 入門 教科書': 'a used thick programming textbook with an invented plain cover: simple abstract blue and green circuit-like lines and a small coffee cup shape, absolutely no text or letters',
    'ガラスのコップ 6個': 'six identical plain clear glass tumblers arranged in two rows of three',
    'ケトルベル 8kg': 'a black cast-iron kettlebell with a wide handle, completely plain round body with no numbers, no letters and no markings',
    'PCスピーカー 2.0ch': 'a pair of two small matching black round desktop computer speakers (left and right) placed side by side with their connecting cable, no logo',
    'ハンカチ 3枚セット': 'three folded cotton handkerchiefs with different simple patterns (small flowers, polka dots, green diamonds) lying side by side, absolutely no text or caption anywhere',
    '漆塗り 汁椀 2客': 'two identical red-brown lacquered wooden soup bowls placed side by side',
    'ラグ 140×200cm': 'a grey low-pile rectangular rug laid flat on a wooden floor in an ordinary living room, seen from slightly above',
    'Apple 35W デュアルUSB-Cポート電源アダプタ': 'a small white compact wall charger cube with folding flat power prongs; its end face has exactly two tiny thin oval USB Type-C slots side by side (small rounded slots about 8mm wide, NOT large rectangular USB-A sockets), completely plain with no logo or text',
    'Panasonic LUMIX TZ95': 'a used black compact travel zoom digital camera with a small grip and a retracted zoom lens, a pop-up viewfinder bump on top, with no markings at all',
    '硬式テニスボール 4球': 'four yellow-green felt tennis balls next to an open clear plastic tennis ball can, no text on the balls or can',
    'ワンポールテント 4人用': 'a beige cone-shaped one-pole teepee tent (a single tall center pole, a pyramid/cone shape with a round base)',
    'iPhone 13 mini 128GB ピンク': 'a small pale pink smartphone seen from the back: plain matte pink glass back with no logo at all, a square camera bump in the top-left corner holding exactly two lenses arranged diagonally',
    'Bose QuietComfort Earbuds II': 'a pair of black wireless earbuds with rounded bean-shaped bodies and soft silicone stability fins (no stems), next to their black pill-shaped charging case with the lid open, no logo',
    'G-SHOCK GA-2100 カシオーク 黒': 'a matte black resin digital-analog sports wristwatch with a thin octagonal bezel (eight-sided case), black dial with simple hands and a small display window, black resin strap, no text or logo on the dial or bezel',
}


def number(items):
    """同じ分類・同じ名前の出品に、何番目か（1から）を付ける。2番目からは、写真のキーを分ける。"""
    seen = collections.Counter()
    for it in items:
        seen[(it['category'], it['name'])] += 1
        it['nth'] = seen[(it['category'], it['name'])]
    return items


def key(it):
    s = it['category'] + '|' + it['name'] + (f"|#{it['nth']}" if it['nth'] > 1 else '')
    return hashlib.sha1(s.encode()).hexdigest()[:16]


def prompt(it, i):
    attrs = ', '.join(f'{k}: {v}' for k, v in it['attributes'].items() if k not in ('damage', 'accessories'))
    # 家具や自転車は、机の上ではなく部屋の床に置く
    big = any(s in it['category'] for s in ('家具', '自転車'))
    place = 'standing on the floor of an ordinary room' if big else 'placed on ' + SURFACES[i % len(SURFACES)]
    what = GENERIC[it['name']] if it['name'] in GENERIC else f"「{it['name']}」 (category: {it['category']}; {attrs})"
    p = (f"A casual photo of a second-hand item for a Japanese flea-market app listing. The item: {what}. "
         f"Condition: {COND.get(it['condition'], 'used')}. "
         f"Taken by an ordinary person with a smartphone at home: the item is {place}, shot from slightly above, "
         "ordinary indoor room light, slightly uneven lighting and soft shadows, not a studio shot, no professional styling, realistic and a little plain. "
         "Square 1:1 framing, the whole item visible and filling most of the frame. Show only the single item (one unit). "
         "One single photograph, not a collage and not a split image. No people, no hands, no faces. "
         "The product must look completely unbranded: plain surfaces with no logo, no emblem and no wordmark anywhere on it "
         "(where the real product has a logo, that spot is simply plain, or the photo shows a side without it). "
         "No trademarks, no readable text, no letters, no price tags, no watermarks, no captions anywhere in the image. "
         "Do not depict any real copyrighted character, real artwork or real cover; if the item is character goods, "
         "show a generic original design of the same kind of item instead.")
    if any(s in it['category'] for s in PRINTED):
        p += (" Because this is printed media, show it with an invented generic cover design made of abstract shapes or a simple illustration "
              "with no title text, no real artwork and no real characters.")
    return p


def pick(items, n):
    by = collections.OrderedDict()
    for it in items:
        by.setdefault(it['category'], []).append(it)
    chosen, depth = [], 0
    while len(chosen) < min(n, len(items)):
        for v in sorted(by.values(), key=lambda v: -len(v)) if depth else by.values():
            if depth < len(v) and len(chosen) < n:
                chosen.append(v[depth])
        depth += 1
    return chosen


def generate(job):
    i, it = job
    k = key(it)
    raw = f'{out}/raw/{k}.png'
    if os.path.exists(raw) and k not in redo:
        return 'skip'
    body = {'contents': [{'role': 'USER', 'parts': [{'text': prompt(it, i)}]}],
            'generationConfig': {'responseModalities': ['IMAGE'], 'imageConfig': {'aspectRatio': '1:1'}}}
    err = ''
    for attempt in range(40):
        model = models[attempt % len(models)]
        url = f'https://aiplatform.googleapis.com/v1/projects/{project}/locations/global/publishers/google/models/{model}:generateContent'
        try:
            req = urllib.request.Request(url, json.dumps(body).encode(), {'Authorization': 'Bearer ' + token(), 'Content-Type': 'application/json'})
            r = json.load(urllib.request.urlopen(req, timeout=180))
            parts = r['candidates'][0].get('content', {}).get('parts', [])
            img = next((p['inlineData'] for p in parts if 'inlineData' in p), None)
            if not img:
                err = 'no image: ' + json.dumps(r, ensure_ascii=False)[:300]
                time.sleep(3)
                continue
            with open(raw, 'wb') as f:
                f.write(base64.b64decode(img['data']))
            with open(f'{out}/raw/{k}.json', 'w') as f:
                json.dump({'name': it['name'], 'category': it['category'], 'model': model, 'usage': r.get('usageMetadata'), 'prompt': prompt(it, i)}, f, ensure_ascii=False, indent=1)
            print('ok', k, model, it['name'], flush=True)
            return 'ok'
        except urllib.error.HTTPError as e:
            err = f'{e.code} {e.read()[:300]}'
            if e.code == 401:
                _token['at'] = 0.0  # トークンが切れた。取り直してやり直す
            time.sleep(4 if len(models) > 1 and attempt % len(models) == 0 else 12)
        except Exception as e:  # 通信の失敗など
            err = repr(e)
            time.sleep(5)
    print('FAIL', k, it['name'], err, flush=True)
    return 'fail'


def to_jpeg(k):
    """正方形に切り、1024px までに縮め、200KB に収まるまで画質と大きさを下げる。"""
    im = Image.open(f'{out}/raw/{k}.png').convert('RGB')
    w, h = im.size
    s = min(w, h)
    im = im.crop(((w - s) // 2, (h - s) // 2, (w - s) // 2 + s, (h - s) // 2 + s))
    if s > MAX_SIDE:
        im = im.resize((MAX_SIDE, MAX_SIDE), Image.LANCZOS)
    for side in (im.size[0], 896, 768):
        if side > im.size[0]:
            continue
        if side != im.size[0]:
            im = im.resize((side, side), Image.LANCZOS)
        for q in (85, 80, 75, 70, 65, 60):
            b = io.BytesIO()
            im.save(b, 'JPEG', quality=q, optimize=True, progressive=True)
            if b.tell() <= MAX_BYTES:
                with open(f'{out}/jpg/{k}.jpg', 'wb') as f:
                    f.write(b.getvalue())
                return
    raise SystemExit(f'{k}: 200KB に収まりません')


items = number(json.load(open(os.path.join(ROOT, 'internal/usecase/seed_demo.json')))['items'])
jobs = [(i, it) for i, it in enumerate(pick(items, limit)) if it['name'] not in NO_PHOTO]
with ThreadPoolExecutor(4) as ex:
    list(ex.map(generate, jobs))
# seed_demo.json の並びで書き出す。前に作って置いてある分（seed_images.json にもう載っている出品）は、出力先に画像がなくても残す
path = os.path.join(ROOT, 'scripts/seed_images.json')
known = {(e['category'], e['name'], e.get('nth', 1)): e['image'] for e in json.load(open(path))} if os.path.exists(path) else {}
entries = []
for it in items:
    k, ref = key(it), (it['category'], it['name'], it['nth'])
    if it['name'] in NO_PHOTO:
        continue
    if os.path.exists(f'{out}/raw/{k}.png'):
        to_jpeg(k)
        known[ref] = OBJECT_PREFIX + k + '.jpg'
    if ref in known:
        e = {'category': it['category'], 'name': it['name'], 'image': known[ref]}
        if it['nth'] > 1:
            e['nth'] = it['nth']  # 同じ分類・同じ名前の出品の、何番目か
        entries.append(e)
with open(path, 'w') as f:
    json.dump(entries, f, ensure_ascii=False, indent=1)
    f.write('\n')
print(len(entries), 'images →', path)
