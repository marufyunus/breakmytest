// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

// Package mcp speaks the Model Context Protocol over stdio.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/marufyunus/breakmytest/internal/tools"
)

// Clients up to 2025-11-25 begin with a handshake. Since 2026-07-28 each
// request stands alone and carries its version. Both kinds are served.
var (
	versions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}
	modern   = "2026-07-28"
)

const (
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServer       = "io.modelcontextprotocol/serverInfo"

	badParams       = -32602
	unknownMethod   = -32601
	unknownRevision = -32022
)

// Server answers MCP messages.
type Server struct {
	Kit     *tools.Kit
	Version string
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type failure struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type reply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *failure        `json:"error,omitempty"`
}

func (s *Server) about() map[string]any {
	return map[string]any{"name": "breakmytest", "title": "Break My Test", "version": s.Version}
}

// standsAlone checks a request of the kind that needs no handshake. It
// returns false for the older kind.
func standsAlone(m message) (bool, *failure) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	json.Unmarshal(m.Params, &p)
	raw, ok := p.Meta[metaVersion]
	if !ok {
		if m.Method == "server/discover" {
			return true, &failure{Code: badParams, Message: "_meta has to carry " + metaVersion + " and " + metaCapabilities}
		}
		return false, nil
	}
	version := ""
	if json.Unmarshal(raw, &version) != nil {
		return true, &failure{Code: badParams, Message: metaVersion + " has to be a text"}
	}
	if _, ok := p.Meta[metaCapabilities]; !ok {
		return true, &failure{Code: badParams, Message: "_meta has to carry " + metaCapabilities}
	}
	if version != modern {
		return true, &failure{Code: unknownRevision, Message: "Unsupported protocol version", Data: map[string]any{"supported": append([]string{modern}, versions...), "requested": version}}
	}
	return true, nil
}

func (s *Server) handle(ctx context.Context, m message) *reply {
	if len(m.ID) == 0 || string(m.ID) == "null" { // a notification
		return nil
	}
	r := &reply{JSONRPC: "2.0", ID: m.ID}
	alone, problem := standsAlone(m)
	if problem != nil {
		r.Error = problem
		return r
	}
	capabilities := map[string]any{"tools": map[string]any{}}
	var result map[string]any
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(m.Params, &p)
		version := versions[0]
		if slices.Contains(versions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		result = map[string]any{"protocolVersion": version, "capabilities": capabilities, "serverInfo": s.about(), "instructions": tools.Instructions()}
	case "server/discover":
		result = map[string]any{"supportedVersions": append([]string{modern}, versions...), "capabilities": capabilities, "instructions": tools.Instructions()}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		list := []any{}
		for _, t := range s.Kit.Tools() {
			list = append(list, map[string]any{"name": t.Name, "title": t.Title, "description": t.About, "inputSchema": t.Schema,
				"annotations": map[string]any{"title": t.Title, "readOnlyHint": t.ReadOnly, "destructiveHint": !t.ReadOnly, "openWorldHint": true}})
		}
		result = map[string]any{"tools": list}
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		d := json.NewDecoder(bytes.NewReader(m.Params))
		d.UseNumber()
		if err := d.Decode(&p); err != nil {
			r.Error = &failure{Code: badParams, Message: "arguments have to be an object"}
			return r
		}
		text, known := s.Kit.Call(ctx, p.Name, p.Arguments)
		if !known {
			r.Error = &failure{Code: badParams, Message: "there is no tool " + p.Name}
			return r
		}
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": strings.HasPrefix(text, "NOT ")}
	default:
		r.Error = &failure{Code: unknownMethod, Message: "breakmytest does not know the method " + m.Method}
		return r
	}
	if alone {
		result["resultType"] = "complete"
		result["_meta"] = map[string]any{metaServer: s.about()}
		if m.Method == "tools/list" || m.Method == "server/discover" { // they only change with the configuration
			result["ttlMs"], result["cacheScope"] = 300000, "private"
		}
	}
	r.Result = result
	return r
}

// answer handles one message or a list of them.
func (s *Server) answer(ctx context.Context, raw []byte) []byte {
	raw = bytes.TrimSpace(raw)
	many := len(raw) > 0 && raw[0] == '['
	var list []message
	var err error
	if many {
		err = json.Unmarshal(raw, &list)
	} else {
		list = make([]message, 1)
		err = json.Unmarshal(raw, &list[0])
	}
	if err != nil || len(list) > 50 {
		return encode(&reply{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &failure{Code: -32700, Message: "this is not a valid message"}})
	}
	replies := make([]*reply, len(list))
	var wg sync.WaitGroup
	for i, m := range list {
		wg.Add(1)
		go func() { defer wg.Done(); replies[i] = s.handle(ctx, m) }()
	}
	wg.Wait()
	replies = slices.DeleteFunc(replies, func(r *reply) bool { return r == nil })
	if len(replies) == 0 {
		return nil
	}
	if many {
		return encode(replies)
	}
	return encode(replies[0])
}

func encode(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

// Stdio serves one client that started this program.
func (s *Server) Stdio(ctx context.Context, in io.Reader, out io.Writer) error {
	lines := bufio.NewReader(in)
	var mu sync.Mutex
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		line, err := lines.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			wg.Add(1)
			work := func() {
				defer wg.Done()
				if a := s.answer(ctx, line); a != nil {
					mu.Lock()
					out.Write(append(a, '\n'))
					mu.Unlock()
				}
			}
			if bytes.Contains(line, []byte(`"tools/call"`)) {
				go work() // slow tests must not hold up other questions
			} else {
				work()
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
