package main

import (
	"io"
	"sync"
)

// limitWriter cesse d'ecrire apres left octets (le journal reste borne meme
// si Elyon tourne longtemps).
type limitWriter struct {
	mu   sync.Mutex
	w    io.Writer
	left int64
}

func (l *limitWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.left <= 0 {
		return len(p), nil
	}
	n := len(p)
	if int64(n) > l.left {
		p = p[:l.left]
	}
	m, err := l.w.Write(p)
	l.left -= int64(m)
	if err != nil {
		return m, err
	}
	return n, nil
}
