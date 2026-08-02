package talkmode

// TurnState: fase giliran percakapan. Idiom Go (enum int) menggantikan dict
// Python (talk.py's `state = {...}` dict polos dgn banyak flag boolean) —
// state eksplisit lebih mudah dijaga korektnesnya drpd kombinasi flag bebas.
type TurnState int

const (
	// Idle: tidak ada aktivitas — mic mendengarkan, speaker diam.
	Idle TurnState = iota
	// Listening: VAD mendeteksi user mulai bicara, mic sedang merekam ucapan.
	Listening
	// Processing: ucapan selesai direkam, sedang STT->LLMHook->TTS (belum ada
	// audio balasan yg diputar).
	Processing
	// Speaking: TTS sedang diputar via speaker (Speaker.Busy()==true).
	Speaking
)

func (s TurnState) String() string {
	switch s {
	case Idle:
		return "Idle"
	case Listening:
		return "Listening"
	case Processing:
		return "Processing"
	case Speaking:
		return "Speaking"
	default:
		return "Unknown"
	}
}
