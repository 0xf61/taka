package ui

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/0xf61/taka/cli/docker"
	"github.com/creack/pty"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

func (s *Server) handleContainerTerm(w http.ResponseWriter, r *http.Request) {
	_, dc, err := s.dockerClient(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")
	if err := docker.ValidateName(id); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	conn, br, hijacked, err := upgradeWebSocket(w, r)
	if err != nil {
		if !hijacked {
			writeJSONError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	defer conn.Close()

	args := docker.TerminalExecArgs(dc, id, docker.TerminalOpts{Record: true})

	cols := uint16(80)
	rows := uint16(24)
	if c, err := strconv.Atoi(r.URL.Query().Get("cols")); err == nil && c > 0 && c <= 500 {
		cols = uint16(c)
	}
	if rw, err := strconv.Atoi(r.URL.Query().Get("rows")); err == nil && rw > 0 && rw <= 200 {
		rows = uint16(rw)
	}

	cmd := docker.DockerRawCmd(r.Context(), dc, args...)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		_ = writeWSFrame(conn, nil, 0x1, []byte("\r\nfailed to start terminal: "+err.Error()+"\r\n"))
		_ = writeWSFrame(conn, nil, 0x8, nil)
		return
	}
	defer func() {
		_ = ptmx.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	var writeMu sync.Mutex
	done := make(chan struct{})
	var once sync.Once
	closeDone := func() { once.Do(func() { close(done) }) }

	// PTY -> WebSocket
	go func() {
		defer closeDone()
		buf := make([]byte, 4096)
		for {
			n, rerr := ptmx.Read(buf)
			if n > 0 {
				if werr := writeWSFrame(conn, &writeMu, 0x2, buf[:n]); werr != nil {
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	// WebSocket -> PTY
	go func() {
		defer closeDone()
		for {
			op, payload, rerr := readWSFrame(br)
			if rerr != nil {
				return
			}
			switch op {
			case 0x8: // close
				_ = writeWSFrame(conn, &writeMu, 0x8, nil)
				return
			case 0x9: // ping
				_ = writeWSFrame(conn, &writeMu, 0xA, payload)
			case 0x1, 0x2:
				if len(payload) > 0 && payload[0] == '{' {
					var msg struct {
						Type string `json:"type"`
						Cols uint16 `json:"cols"`
						Rows uint16 `json:"rows"`
					}
					if json.Unmarshal(payload, &msg) == nil && msg.Type == "resize" && msg.Cols > 0 && msg.Rows > 0 {
						if msg.Cols > 500 {
							msg.Cols = 500
						}
						if msg.Rows > 200 {
							msg.Rows = 200
						}
						_ = pty.Setsize(ptmx, &pty.Winsize{Cols: msg.Cols, Rows: msg.Rows})
						continue
					}
				}
				if _, werr := ptmx.Write(payload); werr != nil {
					return
				}
			}
		}
	}()

	<-done
	_ = writeWSFrame(conn, &writeMu, 0x8, nil)
}

func upgradeWebSocket(w http.ResponseWriter, r *http.Request) (net.Conn, *bufio.Reader, bool, error) {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return nil, nil, false, errors.New("websocket origin mismatch")
		}
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, nil, false, errors.New("expected websocket upgrade")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, nil, false, errors.New("missing Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, nil, false, errors.New("websocket hijack unsupported")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, nil, false, err
	}
	h := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = conn.Close()
		return nil, nil, true, err
	}
	if err := rw.Flush(); err != nil {
		_ = conn.Close()
		return nil, nil, true, err
	}
	return conn, rw.Reader, true, nil
}

func readWSFrame(r *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := hdr[0] & 0x0f
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > 1<<20 {
		return 0, nil, errors.New("frame too large")
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return op, payload, nil
}

func writeWSFrame(conn net.Conn, mu *sync.Mutex, op byte, payload []byte) error {
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	var hdr [10]byte
	hdr[0] = 0x80 | (op & 0x0f)
	n := len(payload)
	hlen := 2
	switch {
	case n < 126:
		hdr[1] = byte(n)
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hlen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hlen = 10
	}
	if _, err := conn.Write(hdr[:hlen]); err != nil {
		return err
	}
	if n > 0 {
		_, err := conn.Write(payload)
		return err
	}
	return nil
}
