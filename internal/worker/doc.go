// Package worker は、jobs テーブルから仕事を取り出し、マッチング・交渉・期限切れ・メール送信の usecase を呼ぶ。
// 呼び出し元は Cloud Scheduler の tick と、画面の定期更新。
package worker
