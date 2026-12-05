# デモ用の相手役の出品（seed_demo.json）に付ける商品写真を、Vertex AI の画像生成で作る。
# 写真はリポジトリに入れず、商品写真のバケットの seed/items/v1/ に置く。どの出品の写真かは scripts/seed_images.json に書く。
#
# 使い方（Pillow と gcloud が必要）:
#   1. 作る:        python3 scripts/gen_seed_images.py <GCPプロジェクト> <出力先のフォルダ> [--limit 239] [--models a,b] [--redo キー,キー]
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


limit = int(opt('--limit', '239'))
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
