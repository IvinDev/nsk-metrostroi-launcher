// Package a2s asks a Source server for its name, map and player count
// (A2S_INFO, with the challenge round servers have required since 2020).
package a2s

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

type Info struct {
	Name       string `json:"name"`
	Map        string `json:"map"`
	Folder     string `json:"folder"`
	Game       string `json:"game"`
	Players    int    `json:"players"`
	MaxPlayers int    `json:"maxPlayers"`
	Bots       int    `json:"bots"`
	Password   bool   `json:"password"`
	VAC        bool   `json:"vac"`
	Version    string `json:"version"`
	Ping       int    `json:"ping"` // ms
}

var query = append([]byte{0xFF, 0xFF, 0xFF, 0xFF, 'T'}, append([]byte("Source Engine Query"), 0)...)

// Query sends A2S_INFO to addr (host:port) and parses the answer.
func Query(addr string, timeout time.Duration) (*Info, error) {
	conn, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	buf := make([]byte, 1400)
	req := query
	for attempt := 0; attempt < 3; attempt++ {
		conn.SetDeadline(time.Now().Add(timeout))
		start := time.Now()
		if _, err := conn.Write(req); err != nil {
			return nil, err
		}
		n, err := conn.Read(buf)
		if err != nil {
			return nil, err
		}
		ping := int(time.Since(start).Milliseconds())
		p := buf[:n]
		if len(p) < 5 || !bytes.Equal(p[:4], []byte{0xFF, 0xFF, 0xFF, 0xFF}) {
			return nil, errors.New("неизвестный ответ сервера")
		}
		switch p[4] {
		case 'A': // challenge: repeat the query with it appended
			if len(p) < 9 {
				return nil, errors.New("короткий challenge")
			}
			req = append(append([]byte{}, query...), p[5:9]...)
			continue
		case 'I':
			info, err := parseInfo(p[5:])
			if err != nil {
				return nil, err
			}
			info.Ping = ping
			return info, nil
		default:
			return nil, errors.New("неизвестный тип ответа")
		}
	}
	return nil, errors.New("сервер не принял challenge")
}

type rd struct {
	b []byte
	p int
}

func (r *rd) str() (string, error) {
	i := bytes.IndexByte(r.b[r.p:], 0)
	if i < 0 {
		return "", errors.New("обрезанный ответ")
	}
	s := string(r.b[r.p : r.p+i])
	r.p += i + 1
	return s, nil
}

func (r *rd) byte() (byte, error) {
	if r.p >= len(r.b) {
		return 0, errors.New("обрезанный ответ")
	}
	r.p++
	return r.b[r.p-1], nil
}

func parseInfo(b []byte) (*Info, error) {
	r := &rd{b: b}
	var in Info
	var err error
	if _, err = r.byte(); err != nil { // protocol
		return nil, err
	}
	if in.Name, err = r.str(); err != nil {
		return nil, err
	}
	if in.Map, err = r.str(); err != nil {
		return nil, err
	}
	if in.Folder, err = r.str(); err != nil {
		return nil, err
	}
	if in.Game, err = r.str(); err != nil {
		return nil, err
	}
	if r.p+2 > len(b) {
		return nil, errors.New("обрезанный ответ")
	}
	_ = binary.LittleEndian.Uint16(b[r.p:]) // app id
	r.p += 2
	var v byte
	if v, err = r.byte(); err != nil {
		return nil, err
	}
	in.Players = int(v)
	if v, err = r.byte(); err != nil {
		return nil, err
	}
	in.MaxPlayers = int(v)
	if v, err = r.byte(); err != nil {
		return nil, err
	}
	in.Bots = int(v)
	r.byte() // server type
	r.byte() // environment
	if v, err = r.byte(); err == nil {
		in.Password = v != 0
	}
	if v, err = r.byte(); err == nil {
		in.VAC = v != 0
	}
	in.Version, _ = r.str()
	return &in, nil
}
