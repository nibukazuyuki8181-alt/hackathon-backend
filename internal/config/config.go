// Package config は、環境変数から設定値を読み込む。
// 設定値はここに集め、既定値もここで決める（docs/変更が効く構成.md）。
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config はアプリ全体の設定値。
type Config struct {
	// Port は HTTP サーバーが待ち受けるポート。Cloud Run は PORT を渡してくる。
	Port string
	// Env は実行環境（local / production）。
	Env string
	// OnCloudRun は、Cloud Run の上で動いているか（Cloud Run が K_SERVICE を渡してくる）。
	OnCloudRun bool
	// AllowedOrigins は、ブラウザからの呼び出しを許可するフロントエンドのURL（CORS）。
	// ALLOWED_ORIGINS にカンマ区切りで指定する。
	AllowedOrigins []string

	// DB の接続先。Cloud Run では INSTANCE_CONNECTION_NAME、ローカルでは DB_HOST を使う。
	DBUser                 string
	DBPassword             string
	DBName                 string
	DBHost                 string
	InstanceConnectionName string
	// MigrateOnStart が true なら、起動時に未適用のマイグレーションを当てる。
	MigrateOnStart bool

	// FirebaseProjectID は、IDトークンの検証先。
	FirebaseProjectID string
	// DemoEmails は、テスト用アカウントとして扱うメールアドレス（カンマ区切り）。
	DemoEmails []string

	// DailyPostLimit は、1人が1日に登録できる出品・探しものの数。
	DailyPostLimit int

	// AIDailyLimit は、1人が1日に使える写真の読み取り・文章の読み取りの回数（それぞれ。AI_DAILY_LIMIT。0 なら上限なし）。
	AIDailyLimit int

	// GCSBucket は商品写真のバケット。空ならローカルのディスク（LocalImagesDir）に置く。
	GCSBucket      string
	LocalImagesDir string
	// PublicBaseURL は、このサーバー自身のURL（ローカルの写真のURLに使う）。
	PublicBaseURL string

	// Gemini の設定。
	GeminiProject       string
	GeminiLocation      string
	GeminiModel         string
	GeminiThinkingLevel string
	GeminiTemperature   float64
	GeminiTimeout       time.Duration
	// GeminiModelLight は軽い判定（一致の判定など）に使うモデル。
	GeminiModelLight string

	// GeminiEmbedModel・GeminiEmbedDims は、マッチングの候補を拾う Embedding のモデルと次元（GEMINI_EMBED_MODEL・GEMINI_EMBED_DIMS）。
	// モデルが空なら Embedding を使わず、今までどおり分類の木の中から候補を選ぶ
	GeminiEmbedModel string
	GeminiEmbedDims  int

	// マッチングと交渉のルール（docs/変更が効く構成.md）
	// MatchCandidateLimit は、ベクトルがまだない相手を、分類の木の中から補う数（MATCH_CANDIDATE_LIMIT）
	MatchCandidateLimit int
	// 12/6: Embedding の類似度の上位 MatchTopK 件を採点し（MATCH_TOP_K）、MatchMinScore 点以上だけ交渉する（MATCH_MIN_SCORE）。
	// 採点は MatchJudgeParallel 件ずつ並べて呼ぶ（MATCH_JUDGE_PARALLEL）
	MatchTopK                 int
	MatchMinScore             int
	MatchJudgeParallel        int
	MaxConcurrentNegotiations int
	// 交渉は複数の相手と同時に進める（12/5）。1つの探しものに並べる商品の数（INTENT_MAX_PARALLEL。既定 3）と、
	// 1つの出品が同時に交渉する購入希望者の数（ITEM_MAX_PARALLEL。既定 5）
	IntentMaxParallel    int
	ItemMaxParallel      int
	NegotiationMaxRounds int
	ApprovalExpiry       time.Duration
	// 取引の期限（取引の安全のルール）。3日ルールと同じように、デモでは短くできる
	ShipDeadline      time.Duration // 購入の確定から、発送するまでの期限（SHIP_DEADLINE。既定 7日）
	AutoCompleteAfter time.Duration // 発送から、受け取りの確認がなくても自動で完了するまで（AUTO_COMPLETE_AFTER。既定 9日）
	// jobs の処理
	TickTimeBudget  time.Duration
	JobMaxAttempts  int
	JobTimeout      time.Duration // job 1つの処理の上限（JOB_TIMEOUT）。貸し出し時間はこれより長くする
	UserRunBudget   time.Duration // 画面を開いている人の定期更新で jobs を進める時間の上限
	TickAudience    string        // /internal/tick の OIDC トークンの audience（Cloud Run の URL）
	TickServiceAcct string        // /internal/tick を呼ぶサービスアカウント（Cloud Scheduler）
	// DemoAutoApprove が true なら、テスト用アカウント側の承認を自動で行う（FEATURE_DEMO_AUTO_APPROVE）。
	DemoAutoApprove bool

	// メール通知（FEATURE_EMAIL）。SMTP_HOST が空なら送らずにログに出す。
	EmailEnabled bool
	// ResearchEnabled なら出品の下調べをする（FEATURE_RESEARCH）。ResearchSearch なら Google 検索を使う（RESEARCH_SEARCH）
	// RequireEmailVerified なら、メールアドレスの確認が済んでいない人はアプリの機能を使えない（REQUIRE_EMAIL_VERIFIED）
	RequireEmailVerified bool
	ResearchEnabled      bool
	// ShippingStep は、発送してから配送の状況が「発送中」「配達中」へ進む間隔（SHIPPING_STEP。配送会社とはつながないので時間で進める）
	ShippingStep   time.Duration
	ResearchSearch bool
	SMTPHost       string
	SMTPPort       string
	SMTPUser       string
	SMTPPassword   string
	MailFrom       string
	AppBaseURL     string // メールに入れるアプリのURL
}

// Load は環境変数から設定値を読み込む。設定されていない値は既定値を使う。
func Load() Config {
	return Config{
		Port:           getEnv("PORT", "8080"),
		Env:            getEnv("APP_ENV", "local"),
		OnCloudRun:     getEnv("K_SERVICE", "") != "",
		AllowedOrigins: splitList(getEnv("ALLOWED_ORIGINS", "http://localhost:5173")),

		DBUser:                 getEnv("DB_USER", "root"),
		DBPassword:             getEnv("DB_PASSWORD", "local"),
		DBName:                 getEnv("DB_NAME", "hackathon"),
		DBHost:                 getEnv("DB_HOST", "127.0.0.1:3306"),
		InstanceConnectionName: getEnv("INSTANCE_CONNECTION_NAME", ""),
		MigrateOnStart:         getEnv("MIGRATE_ON_START", "true") == "true",

		FirebaseProjectID: getEnv("FIREBASE_PROJECT_ID", "uttc-c10-nibu-kazuyuki-d46b34"),
		DemoEmails:        splitList(getEnv("DEMO_EMAILS", "")),

		DailyPostLimit: getInt("DAILY_POST_LIMIT", 20),
		AIDailyLimit:   getInt("AI_DAILY_LIMIT", 100),

		GCSBucket:      getEnv("GCS_BUCKET", ""),
		LocalImagesDir: getEnv("LOCAL_IMAGES_DIR", "./tmp/images"),
		PublicBaseURL:  getEnv("PUBLIC_BASE_URL", "http://localhost:8080"),

		GeminiProject:       getEnv("GEMINI_PROJECT", "uttc-c10-nibu-kazuyuki-d46b34"),
		GeminiLocation:      getEnv("GEMINI_LOCATION", "global"),
		GeminiModel:         getEnv("GEMINI_MODEL", "gemini-3.5-flash"),
		GeminiThinkingLevel: getEnv("GEMINI_THINKING_LEVEL", "low"),
		GeminiTemperature:   getFloat("GEMINI_TEMPERATURE", 0.2),
		GeminiTimeout:       getDuration("GEMINI_TIMEOUT", 45*time.Second),
		GeminiModelLight:    getEnv("GEMINI_MODEL_LIGHT", "gemini-3.1-flash-lite"),

		GeminiEmbedModel: getEnv("GEMINI_EMBED_MODEL", "gemini-embedding-001"),
		GeminiEmbedDims:  getInt("GEMINI_EMBED_DIMS", 768),

		MatchCandidateLimit: getInt("MATCH_CANDIDATE_LIMIT", 10),
		MatchTopK:           getInt("MATCH_TOP_K", 20),
		MatchMinScore:       getInt("MATCH_MIN_SCORE", 75),
		MatchJudgeParallel:  getInt("MATCH_JUDGE_PARALLEL", 5),
		// 1つの探しものが3件を同時に進めるので、20組ぶん（3件×20）まで同時に進める。
		// Gemini の呼び出しの数は、job を1つずつ処理する数（画面を開いている人＋tick）で決まり、この上限では増えない。
		// 12/6 に本番と同じ件数で試したところ、15 では探しもの15件のうち6件が上限で3〜7分待たされた（429 は 0 回）。
		// 60 では待ちがなく、1分に 78 回呼んでも 429 は 0 回だった
		MaxConcurrentNegotiations: getInt("MAX_CONCURRENT_NEGOTIATIONS", 60),
		IntentMaxParallel:         getInt("INTENT_MAX_PARALLEL", 3),
		ItemMaxParallel:           getInt("ITEM_MAX_PARALLEL", 5),
		NegotiationMaxRounds:      getInt("NEGOTIATION_MAX_ROUNDS", 4),
		ApprovalExpiry:            getDuration("APPROVAL_EXPIRY", 72*time.Hour),
		ShipDeadline:              getDuration("SHIP_DEADLINE", 7*24*time.Hour),
		AutoCompleteAfter:         getDuration("AUTO_COMPLETE_AFTER", 9*24*time.Hour),
		TickTimeBudget:            getDuration("TICK_TIME_BUDGET", 50*time.Second),
		JobMaxAttempts:            getInt("JOB_MAX_ATTEMPTS", 3),
		JobTimeout:                getDuration("JOB_TIMEOUT", 90*time.Second),
		UserRunBudget:             getDuration("USER_RUN_BUDGET", 8*time.Second),
		TickAudience:              getEnv("TICK_AUDIENCE", ""),
		TickServiceAcct:           getEnv("TICK_SERVICE_ACCOUNT", ""),
		DemoAutoApprove:           getEnv("FEATURE_DEMO_AUTO_APPROVE", "true") == "true",

		EmailEnabled:         getEnv("FEATURE_EMAIL", "true") == "true",
		ResearchEnabled:      getEnv("FEATURE_RESEARCH", "true") == "true",
		ShippingStep:         getDuration("SHIPPING_STEP", 3*time.Minute),
		RequireEmailVerified: getEnv("REQUIRE_EMAIL_VERIFIED", "true") == "true",
		ResearchSearch:       getEnv("RESEARCH_SEARCH", "true") == "true",
		SMTPHost:             getEnv("SMTP_HOST", ""),
		SMTPPort:             getEnv("SMTP_PORT", "587"),
		SMTPUser:             getEnv("SMTP_USER", ""),
		SMTPPassword:         getEnv("SMTP_PASSWORD", ""),
		MailFrom:             getEnv("MAIL_FROM", ""),
		AppBaseURL:           getEnv("APP_BASE_URL", "http://localhost:5173"),
	}
}

// Validate は、起動してはいけない設定を見つける。
// /internal/*（jobs の実行・デモ用データの入れ直し など）は、設定が抜けたら「開く」のではなく「閉じる」:
// Cloud Run の上で、呼び出し元の検証に使う値（TICK_AUDIENCE と TICK_SERVICE_ACCOUNT）が空なら起動しない。
func (c Config) Validate() error {
	if c.OnCloudRun && (c.TickAudience == "" || c.TickServiceAcct == "") {
		return errors.New("TICK_AUDIENCE と TICK_SERVICE_ACCOUNT を設定してください（Cloud Run では /internal/* を検証なしで開けません）")
	}
	return nil
}

// AllowUnverifiedInternal は、/internal/* を検証なしで通してよいか。ローカル開発（Cloud Run の外で APP_ENV=local）だけ。
func (c Config) AllowUnverifiedInternal() bool {
	return c.Env == "local" && !c.OnCloudRun
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, strings.TrimRight(v, "/"))
		}
	}
	return out
}

func getFloat(key string, fallback float64) float64 {
	if v, err := strconv.ParseFloat(getEnv(key, ""), 64); err == nil {
		return v
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	if v, err := time.ParseDuration(getEnv(key, "")); err == nil {
		return v
	}
	return fallback
}

func getInt(key string, fallback int) int {
	if v, err := strconv.Atoi(getEnv(key, "")); err == nil {
		return v
	}
	return fallback
}
