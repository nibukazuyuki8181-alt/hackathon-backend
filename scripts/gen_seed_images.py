# デモ用の相手役の出品（seed_demo.json）に付ける商品写真を、Vertex AI の画像生成で作る。
# 写真はリポジトリに入れず、商品写真のバケットの seed/items/v1/ に置く。どの出品の写真かは scripts/seed_images.json に書く。
#
# 使い方（Pillow と gcloud が必要）:
#   1. 作る:        python3 scripts/gen_seed_images.py <GCPプロジェクト> <出力先のフォルダ> [--limit 100] [--models a,b] [--redo キー,キー]
#                   <出力先>/raw に元の画像、<出力先>/jpg に JPEG（正方形・1024px まで・200KB まで）ができ、scripts/seed_images.json を書き直す。
#                   もうある画像は作り直さない（--redo で指定したものだけ作り直す）。--limit を増やせば、残りの出品の分を足せる。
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


limit = int(opt('--limit', '100'))
models = opt('--models', 'gemini-3.1-flash-lite-image,gemini-2.5-flash-image').split(',')
redo = set(filter(None, opt('--redo', '').split(',')))
token = subprocess.check_output(['gcloud', 'auth', 'print-access-token']).decode().strip()
os.makedirs(f'{out}/raw', exist_ok=True)
os.makedirs(f'{out}/jpg', exist_ok=True)

SURFACES = ['a light wooden desk', 'a beige wooden floor', 'a white bed sheet', 'a grey carpet', 'a tatami mat', 'a plain white table', 'a dark wooden table']
COND = {'new': 'brand new, unused', 'like_new': 'almost unused, very clean', 'good': 'used but in good shape, light signs of use',
        'fair': 'clearly used, with some scuffs and wear', 'poor': 'heavily used and worn'}
# 表紙やパッケージに題名・絵がのる分類。実在の作品の絵や題名を出さない
PRINTED = ('本 >', '音楽 > CD', '音楽 > レコード', '映像 >', 'ゲームソフト', 'ボードゲーム')


def key(it):
    return hashlib.sha1((it['category'] + '|' + it['name']).encode()).hexdigest()[:16]


def prompt(it, i):
    attrs = ', '.join(f'{k}: {v}' for k, v in it['attributes'].items() if k not in ('damage', 'accessories'))
    # 家具や自転車は、机の上ではなく部屋の床に置く
    big = any(s in it['category'] for s in ('家具', '自転車'))
    place = 'standing on the floor of an ordinary room' if big else 'placed on ' + SURFACES[i % len(SURFACES)]
    p = (f"A casual photo of a second-hand item for a Japanese flea-market app listing. The item: 「{it['name']}」 (category: {it['category']}; {attrs}). "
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
            req = urllib.request.Request(url, json.dumps(body).encode(), {'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json'})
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


items = json.load(open(os.path.join(ROOT, 'internal/usecase/seed_demo.json')))['items']
jobs = list(enumerate(pick(items, limit)))
with ThreadPoolExecutor(2) as ex:
    list(ex.map(generate, jobs))
# seed_demo.json の並びで書き出す。前に作って置いてある分（seed_images.json にもう載っている出品）は、出力先に画像がなくても残す
path = os.path.join(ROOT, 'scripts/seed_images.json')
known = {(e['category'], e['name']): e['image'] for e in json.load(open(path))} if os.path.exists(path) else {}
entries = []
for it in items:
    k = key(it)
    if os.path.exists(f'{out}/raw/{k}.png'):
        to_jpeg(k)
        known[(it['category'], it['name'])] = OBJECT_PREFIX + k + '.jpg'
    if (it['category'], it['name']) in known and not any(e['category'] == it['category'] and e['name'] == it['name'] for e in entries):
        entries.append({'category': it['category'], 'name': it['name'], 'image': known[(it['category'], it['name'])]})
with open(path, 'w') as f:
    json.dump(entries, f, ensure_ascii=False, indent=1)
    f.write('\n')
print(len(entries), 'images →', path)
