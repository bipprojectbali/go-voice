package stt

// chunk.go: v1 TIDAK menangani sliding-window canggih utk audio >30 detik —
// PadOrTrimAudio (mel.go) cukup: audio lebih panjang dari ChunkSamples
// DIPOTONG di 30 detik pertama, sisanya diabaikan.
//
// Ini keterbatasan yang DISENGAJA (bukan lupa), sesuai keputusan plan M2:
// talk-mode (target utama go-voice) berupa giliran bicara PENDEK (barge-in
// conversational), bukan transkripsi dokumen/podcast panjang — jadi window
// tunggal 30 detik Whisper native sudah cukup utk v1. Kalau nanti butuh
// audio >30 detik (mis. command "stt" batch utk file panjang), tambahkan
// sliding-window dgn overlap di sini — BELUM diimplementasikan, jangan
// asumsikan Transcribe() menangani ini secara otomatis.
