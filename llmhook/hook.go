// Package llmhook mendefinisikan satu titik ekstensi supaya go-voice bisa
// disambungkan ke LLM proxy EKSTERNAL (mis. qwen-proxy, claude-proxy milik
// user) TANPA LLM itu sendiri jadi bagian go-voice v1 — sesuai keputusan
// desain: go-voice cuma STT+TTS+AEC+VAD, orkestrasi LLM ada di luar.
//
// Bentuk interface (sinkron/blocking, bukan streaming) dipilih berdasar pola
// yang SUDAH ADA & terverifikasi di infrastruktur user (qwen_proxy_client.py,
// project wibu-agent — request-reply satu-shot, OpenAI chat-completions
// style): func(...) (string, error) — bukan callback streaming, krn baik
// qwen-proxy maupun localai_client.py sama-sama non-streaming (bahkan
// stream=true di server TTS terbukti tidak menurunkan latensi, dicatat di
// talk2.py). Kalau nanti butuh partial-reply utk TTS incremental, tambah
// varian streaming sbg OPSI TAMBAHAN — jangan ubah hook ini jadi wajib
// streaming (over-engineering utk kebutuhan yg belum ada).
package llmhook

import "context"

// ChatMessage: satu giliran percakapan, format OpenAI chat-completions
// (role: "system"|"user"|"assistant").
type ChatMessage struct {
	Role    string
	Content string
}

// Hook menerima riwayat percakapan + transkrip ucapan terbaru, mengembalikan
// balasan teks PENUH (bukan potongan) utk diucapkan via TTS.
//
// KETERBATASAN v1 (dicatat eksplisit, bukan disembunyikan — lihat
// talkmode/turn.go): krn Hook sinkron/blocking, barge-in SAAT Hook sedang
// berjalan TIDAK BISA membatalkan in-flight call — cuma bisa membuang
// response begitu tiba. Ini beda dari talk.py (yg pakai WebSocket streaming
// + response.cancel eksplisit ke server) krn arsitektur request-reply
// generik tidak selalu punya mekanisme cancel sisi server.
type Hook func(ctx context.Context, history []ChatMessage, transcript string) (reply string, err error)
