// Package handler は HTTP の入出力を担当する。業務のルールはここに書かず、usecase を呼ぶ。
package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// Deps は、ルーターが使う依存。組み立ては cmd/server で行う。
type Deps struct {
	// AllowedOrigins は、ブラウザからの呼び出しを許可するフロントエンドのURL。
	AllowedOrigins []string
	Auth           domain.AuthVerifier
	Users          *usecase.UserUsecase
	Images         *usecase.ImageUsecase
	Analyze        *usecase.AnalyzeUsecase
	Items          *usecase.ItemUsecase
	Intents        *usecase.IntentUsecase
	Negotiations   *usecase.NegotiationUsecase
	Conversations  *usecase.ConversationUsecase
	Notifications  *usecase.NotificationUsecase
	Home           *usecase.HomeUsecase
	Trades         *usecase.TradeUsecase
	Agent          *usecase.AgentUsecase
	Reports        *usecase.ReportUsecase
	// Likes は、候補の商品への「いいね」（PUT・DELETE /items/{id}/like）。nil なら呼び出し口を作らず、候補・詳細にも liked を入れない。
	Likes *usecase.LikeUsecase
	// Voice は、音声入力の書き起こし（POST /voice/transcribe）。nil なら呼び出し口を作らない。
	Voice *usecase.VoiceUsecase
	// Help は、使い方を AI に聞く口（POST /help/ask）。nil なら呼び出し口を作らない。
	Help *usecase.HelpUsecase
	// Replies は、返信アシスト（POST /conversations/{id}/reply-suggestions）。nil なら呼び出し口を作らない。
	Replies *usecase.ReplyUsecase
	// Public は、ログインなしで読める設定（GET /config）
	Public PublicConfig
	// RequireEmailVerified なら、メールアドレスの確認が済んでいない人はアプリの機能を使えない（GET/POST /me は使える）
	RequireEmailVerified bool
	// Tick は jobs を進める設定。Runner が nil なら呼び出し口を作らない。
	Tick TickConfig
	// Storage は、写真の署名付きURLを作るのに使う。
	Storage domain.ImageStorage
	// LocalImagesDir は、ローカル開発で写真をディスクから配るときのフォルダ。本番では空。
	LocalImagesDir string
}

// NewRouter は、アプリのすべての HTTP ルートを登録したハンドラーを返す。
func NewRouter(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /restrictions", restrictions)
	mux.HandleFunc("GET /config", d.Public.get)

	if d.Auth != nil && d.Users != nil {
		auth := requireAuth(d.Auth)
		me := &meHandler{users: d.Users, images: d.Images, storage: d.Storage}
		mux.Handle("GET /me", auth(http.HandlerFunc(me.get)))
		mux.Handle("POST /me", auth(http.HandlerFunc(me.register)))

		user := func(h http.HandlerFunc) http.Handler { return auth(requireUser(d.Users, d.RequireEmailVerified)(h)) }
		mux.Handle("PATCH /me", user(me.update))
		mux.Handle("GET /me/ratings", user(me.ratings))
		if d.Images != nil {
			mux.Handle("POST /me/avatar", user(me.avatar))
		}
		if d.Analyze != nil {
			items := &itemHandler{images: d.Images, analyze: d.Analyze}
			mux.Handle("GET /categories", user(items.categories))
			mux.Handle("POST /items/images", user(items.uploadImage))
			mux.Handle("POST /items/analyze", user(items.analyzeItem))
		}
		if d.Items != nil {
			own := &ownItemHandler{items: d.Items, analyze: d.Analyze, storage: d.Storage}
			if d.Analyze != nil {
				mux.Handle("POST /items/{id}/images", user(own.addImages))
			}
			mux.Handle("POST /items", user(own.create))
			mux.Handle("GET /me/items", user(own.list))
			mux.Handle("GET /items/{id}", user(own.get))
			mux.Handle("PATCH /items/{id}", user(own.update))
			mux.Handle("DELETE /items/{id}", user(own.delete))
		}
		if d.Likes != nil {
			lh := &likeHandler{likes: d.Likes}
			mux.Handle("PUT /items/{id}/like", user(lh.put))
			mux.Handle("DELETE /items/{id}/like", user(lh.delete))
		}
		if d.Tick.Runner != nil {
			mux.Handle("POST /jobs/run", user(d.Tick.runForUser))
		}
		if d.Negotiations != nil {
			nh := &negotiationHandler{negs: d.Negotiations, likes: d.Likes, storage: d.Storage}
			mux.Handle("GET /negotiations/{id}", user(nh.get))
			mux.Handle("GET /me/negotiations", user(nh.list))
			mux.Handle("POST /negotiations/{id}/approve", user(nh.approve))
			mux.Handle("POST /negotiations/{id}/decline", user(nh.decline))
			mux.Handle("POST /negotiations/{id}/redo", user(nh.redo))
			mux.Handle("GET /me/orders", user(nh.orders))
			mux.Handle("POST /orders/{id}/ship", user(nh.ship))
			if d.Trades != nil {
				th := &tradeHandler{trades: d.Trades, storage: d.Storage, nh: nh}
				nh.trades = d.Trades
				mux.Handle("GET /orders/{id}", user(th.trade))
				mux.Handle("POST /orders/{id}/receive", user(th.receive))
				mux.Handle("POST /orders/{id}/rating", user(th.rate))
				mux.Handle("POST /orders/{id}/cancel-request", user(th.requestCancel))
				mux.Handle("POST /orders/{id}/cancel-respond", user(th.respondCancel))
				mux.Handle("GET /me/address", user(th.address))
				mux.Handle("PUT /me/address", user(th.setAddress))
				mux.Handle("GET /me/payment", user(th.payment))
				mux.Handle("PUT /me/payment", user(th.setPayment))
			}
		}
		if d.Voice != nil {
			vh := &voiceHandler{voice: d.Voice}
			mux.Handle("POST /voice/transcribe", user(vh.transcribe))
		}
		if d.Help != nil {
			hh := &helpHandler{help: d.Help}
			mux.Handle("POST /help/ask", user(hh.ask))
		}
		if d.Reports != nil {
			rh := &reportHandler{reports: d.Reports}
			mux.Handle("POST /reports", user(rh.create))
		}
		if d.Agent != nil {
			ah := &agentHandler{agent: d.Agent, storage: d.Storage}
			mux.Handle("GET /me/agent", user(ah.get))
		}
		if d.Notifications != nil {
			nt := &notificationHandler{notes: d.Notifications}
			mux.Handle("GET /notifications", user(nt.list))
			mux.Handle("GET /notifications/unread", user(nt.unread))
			mux.Handle("POST /notifications/read", user(nt.read))
		}
		if d.Home != nil {
			hh := &homeHandler{home: d.Home}
			mux.Handle("GET /features", user(hh.features))
		}
		if d.Conversations != nil {
			ch := &conversationHandler{convs: d.Conversations, replies: d.Replies, storage: d.Storage}
			mux.Handle("GET /conversations", user(ch.list))
			mux.Handle("GET /conversations/{id}", user(ch.get))
			mux.Handle("GET /conversations/{id}/messages", user(ch.messages))
			mux.Handle("POST /conversations/{id}/messages", user(ch.send))
			mux.Handle("GET /conversations/{id}/partner", user(ch.partner))
			if d.Replies != nil {
				mux.Handle("POST /conversations/{id}/reply-suggestions", user(ch.replySuggestions))
			}
		}
		if d.Intents != nil {
			ih := &intentHandler{intents: d.Intents, storage: d.Storage}
			mux.Handle("POST /intents/parse", user(ih.parse))
			mux.Handle("POST /intents", user(ih.create))
			mux.Handle("GET /me/intents", user(ih.list))
			mux.Handle("GET /intents/{id}", user(ih.get))
			mux.Handle("PATCH /intents/{id}", user(ih.update))
			mux.Handle("DELETE /intents/{id}", user(ih.delete))
		}
	}
	if d.Tick.Runner != nil {
		mux.HandleFunc("POST /internal/tick", d.Tick.tick)
		mux.HandleFunc("POST /internal/mail-test", d.Tick.mailTest)
		mux.HandleFunc("POST /internal/seed", d.Tick.seed)
		mux.HandleFunc("POST /internal/sample", d.Tick.sample)
		mux.HandleFunc("POST /internal/history", d.Tick.history)
	}
	if d.LocalImagesDir != "" {
		mux.Handle("GET /local-images/", http.StripPrefix("/local-images/", http.FileServer(http.Dir(d.LocalImagesDir))))
	}

	return cors(d.AllowedOrigins, mux)
}

// health は、サーバーが動いていることを返す。Cloud Run の動作確認に使う。
func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
