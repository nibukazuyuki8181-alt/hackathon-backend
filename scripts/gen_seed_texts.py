# デモ用の相手役の出品（seed_demo.json）に付ける、商品ごとの説明（2〜3文）と項目（付属品・傷や汚れ）の下書きを、Vertex AI の Gemini で作る。
# 写真があれば写真も見せて、色などが写真と食い違わないようにする。下書きは scripts/seed_texts.json に書く。
# 全件を一覧で読み、事実と違うもの（型番の仕様・実在しない機能など）は seed_texts.json を手で直す（直したものは作り直さない）。
#
# 使い方（gcloud が必要）:
#   1. 下書き:      python3 scripts/gen_seed_texts.py <GCPプロジェクト> <写真のフォルダ（gen_seed_images.py の出力先/jpg）> [--redo キー,キー] [--model gemini-3.5-flash]
#                   seed_texts.json にもう載っている出品は作り直さない（--redo で「分類|商品名|何番目か」を指定したものだけ作り直す）。
#   2. データに書く: python3 scripts/gen_seed_demo.py internal/usecase/seed_demo.json
import base64, collections, hashlib, json, os, re, subprocess, sys, time, urllib.error, urllib.request
from concurrent.futures import ThreadPoolExecutor

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PATH = os.path.join(ROOT, 'scripts/seed_texts.json')
args = sys.argv[1:]
project, photos = args[0], args[1]


def opt(name, default):
    return args[args.index(name) + 1] if name in args else default


model = opt('--model', 'gemini-3.5-flash')
redo = set(filter(None, opt('--redo', '').split(',')))
_token = {'value': '', 'at': 0.0}


def token():
    if time.time() - _token['at'] > 1800:
        _token['value'] = subprocess.check_output(['gcloud', 'auth', 'print-access-token']).decode().strip()
        _token['at'] = time.time()
    return _token['value']


COND = {'new': '新品・未使用', 'like_new': '未使用に近い', 'good': '目立った傷や汚れなし', 'fair': 'やや傷や汚れあり', 'poor': '傷や汚れあり'}
LABEL = {'brand': 'ブランド', 'model': '型番・モデル', 'storage_gb': '容量(GB)', 'max_output_w': '最大出力(W)', 'ports': '端子', 'capacity_mah': '容量(mAh)',
         'color': '色', 'connection': '接続', 'noise_cancelling': 'ノイズキャンセリング', 'lens_included': 'レンズ', 'sensor_size': 'センサーサイズ',
         'dimensions': '大きさ', 'device_type': '種類', 'platform': '対応機種', 'age': '対象年齢', 'author': '著者・アーティスト', 'size': 'サイズ',
         'material': '素材', 'capacity_l': '容量(L)'}

RULES = """あなたはフリマアプリの出品者です。次の商品の「商品の説明」を、日本語のです・ます調で2〜3文（全体で120字以内）書いてください。
あわせて、項目「付属品」と「傷や汚れ」の値を決めてください。

書いてよいこと:
- 商品の状態（下の「状態」と食い違わないこと）、傷や汚れの様子
- 色・サイズ・素材など（下の項目にあるもの、または写真ではっきり分かる色）
- おおよその使った期間や使い方（例: 「半年ほど使いました」「数回使っただけです」。新品・未使用なら使っていないこと）
- 付属品（あなたが決めた「付属品」と同じものだけ。なければ本体のみであること）
- どんな人・場面に向くか（一般的に言えることだけ）
- 本・漫画・CD などは、広く知られている作品なら、ジャンルや読みやすさ・対象年齢をひとこと（あらすじや結末は書かない）

書かないこと:
- 金額・値段・値下げ・「〜円」・「これ以上なら」・送料・即購入・コメント・交渉の話
- 下の項目にない数値の仕様（容量・出力・重さ・発売年など）。型番から推測した細かい仕様や機能も書かない
- 写真に写っていないもの、実在しない機能、メーカーの宣伝文句、絵文字、記号の飾り
- 誰かの個人情報、シリアル番号

「付属品」は、その商品を中古で出すときによくある範囲で、控えめに決めてください（例: 「充電ケーブル」「箱・説明書」「なし（本体のみ）」）。
新品・未使用・未開封なら「箱」などでよい。本・服・小物などはふつう「なし」。
「傷や汚れ」は状態に合わせてください（新品・未使用に近い → 「なし」、目立った傷なし → 「目立った傷なし」か小さなすり傷程度、やや傷あり・傷あり → 具体的に）。

答えは JSON だけで、{"description": "...", "accessories": "...", "damage": "..."} の形にしてください。"""


def number(items):
    seen = collections.Counter()
    for it in items:
        seen[(it['category'], it['name'])] += 1
        it['nth'] = seen[(it['category'], it['name'])]
    return items


def ref(it):
    return f"{it['category']}|{it['name']}|{it['nth']}"


def ask(it):
    facts = [f"分類: {it['category']}", f"商品名: {it['name']}", f"状態: {COND.get(it['condition'], it['condition'])}"]
    for k, v in it['attributes'].items():
        if k in ('damage', 'accessories') or not v:
            continue
        facts.append(f"{LABEL.get(k, k)}: {v}")
    if it['attributes'].get('accessories', 'なし') != 'なし':
        facts.append(f"付属品（決まっている）: {it['attributes']['accessories']}")
    parts = [{'text': RULES + '\n\n商品:\n' + '\n'.join(facts)}]
    img = it.get('image')
    if img:
        p = os.path.join(photos, os.path.basename(img))
        if os.path.exists(p):
            parts.append({'inlineData': {'mimeType': 'image/jpeg', 'data': base64.b64encode(open(p, 'rb').read()).decode()}})
            parts[0]['text'] += '\n\n（この出品の写真を添えます。色などは写真と食い違わないように）'
    if len(parts) == 1:
        parts[0]['text'] += '\n\n（写真はありません。色や柄は、商品名・項目に書いてあるものだけを書く）'
    body = {'contents': [{'role': 'USER', 'parts': parts}],
            'generationConfig': {'responseMimeType': 'application/json', 'temperature': 0.4, 'thinkingConfig': {'thinkingLevel': 'low'}}}
    url = f'https://aiplatform.googleapis.com/v1/projects/{project}/locations/global/publishers/google/models/{model}:generateContent'
    err = ''
    for attempt in range(12):
        try:
            req = urllib.request.Request(url, json.dumps(body).encode(), {'Authorization': 'Bearer ' + token(), 'Content-Type': 'application/json'})
            r = json.load(urllib.request.urlopen(req, timeout=120))
            text = ''.join(p.get('text', '') for p in r['candidates'][0]['content']['parts'] if not p.get('thought'))
            out = json.loads(re.sub(r'^```(json)?|```$', '', text.strip()))
            if not all(isinstance(out.get(k), str) and out[k].strip() for k in ('description', 'accessories', 'damage')):
                raise ValueError(text[:200])
            print('ok', ref(it), flush=True)
            return {'description': out['description'].strip(), 'accessories': out['accessories'].strip(), 'damage': out['damage'].strip(),
                    'usage': r.get('usageMetadata', {})}
        except urllib.error.HTTPError as e:
            err = f'{e.code} {e.read()[:200]}'
            if e.code == 401:
                _token['at'] = 0.0  # トークンが切れた。取り直してやり直す
            if e.code in (400, 403, 404):
                break  # やり直しても変わらない
            time.sleep(5 + attempt * 3)
        except Exception as e:  # 形の崩れた答え・通信の失敗
            err = repr(e)
            time.sleep(3)
    print('FAIL', ref(it), err, flush=True)
    return None


items = number(json.load(open(os.path.join(ROOT, 'internal/usecase/seed_demo.json')))['items'])
known = {}
if os.path.exists(PATH):
    for e in json.load(open(PATH)):
        known[f"{e['category']}|{e['name']}|{e.get('nth', 1)}"] = e
todo = [it for it in items if ref(it) not in known or ref(it) in redo]
token()
usage = collections.Counter()
with ThreadPoolExecutor(6) as ex:
    for it, got in zip(todo, ex.map(ask, todo)):
        if not got:
            continue
        for k in ('promptTokenCount', 'candidatesTokenCount', 'thoughtsTokenCount'):
            usage[k] += got['usage'].get(k, 0)
        e = {'category': it['category'], 'name': it['name'], 'description': got['description'],
             'attributes': {'accessories': got['accessories'], 'damage': got['damage']}}
        if it['nth'] > 1:
            e['nth'] = it['nth']
        known[ref(it)] = e
# seed_demo.json の並びで書き出す
entries = [known[ref(it)] for it in items if ref(it) in known]
with open(PATH, 'w') as f:
    json.dump(entries, f, ensure_ascii=False, indent=1)
    f.write('\n')
print(len(todo), 'asked', len(entries), 'texts →', PATH, dict(usage))
