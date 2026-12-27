/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package redis

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/stdlib/testing/assert"
)

// scriptTerm records every script command it receives and answers from the
// scripted reply/error sequences.
type scriptTerm struct {
	cmds    []string
	args    [][]any
	replies []any
	errs    []error
}

func (t *scriptTerm) Do(_ context.Context, _ string, b *CmdBase) error {
	i := len(t.cmds)
	t.cmds = append(t.cmds, b.Cmd())
	t.args = append(t.args, append([]any(nil), b.Args()...))
	var reply any = int64(1)
	if i < len(t.replies) {
		reply = t.replies[i]
	}
	var err error
	if i < len(t.errs) {
		err = t.errs[i]
	}
	b.SetResult(reply, err)
	return err
}

func (*scriptTerm) Batch(context.Context, string, []*CmdBase) error { panic("unused") }
func (*scriptTerm) Close() error                                    { return nil }
func (*scriptTerm) Stats() connpool.PoolStats                       { return connpool.PoolStats{} }

func newScriptClient(t *testing.T, term Terminal) *Client {
	t.Helper()
	return NewClient(testRuntime(), ClientConfig{System: "redis", Service: "redis:test"}, term)
}

// TestEvalSendsEVALSHAWithKeysAndArgs pins the script entry's argv: the SHA
// first, then numkeys, the declared keys at positions 2.. and the caller's
// args, with those key positions published for key-rewriting layers.
func TestEvalSendsEVALSHAWithKeysAndArgs(t *testing.T) {
	term := &scriptTerm{replies: []any{int64(7)}}
	c := newScriptClient(t, term)

	cmd := Eval[int64](context.Background(), c, "return 7", []string{"k1", "k2"}, "a", 2)
	assert.That(t, cmd.KeyPos()).Equal([]int{2, 3})
	n, err := cmd.Result()
	assert.Error(t, err).Nil()
	assert.Number(t, n).Equal(7)
	assert.That(t, term.cmds).Equal([]string{"EVALSHA"})
	if len(term.args[0]) != 6 {
		t.Fatalf("args = %v, want 6 words", term.args[0])
	}
	assert.String(t, term.args[0][0].(string)).Equal(scriptSHA("return 7"))
	assert.Number(t, term.args[0][1].(int)).Equal(2)
	assert.String(t, term.args[0][2].(string)).Equal("k1")
	assert.String(t, term.args[0][3].(string)).Equal("k2")
	assert.String(t, term.args[0][4].(string)).Equal("a")
	assert.Number(t, term.args[0][5].(int)).Equal(2)
}

// TestEvalFallsBackToEvalOnNOSCRIPT pins the cold-cache path: the second
// command carries the script itself and keeps the same key positions.
func TestEvalFallsBackToEvalOnNOSCRIPT(t *testing.T) {
	term := &scriptTerm{
		replies: []any{nil, int64(1)},
		errs:    []error{errors.New("NOSCRIPT No matching script. Please use EVAL."), nil},
	}
	c := newScriptClient(t, term)

	n, err := Eval[int64](context.Background(), c, "return 1", []string{"k"}, "v").Result()
	assert.Error(t, err).Nil()
	assert.Number(t, n).Equal(1)
	assert.That(t, term.cmds).Equal([]string{"EVALSHA", "EVAL"})
	if len(term.args[1]) != 4 {
		t.Fatalf("fallback args = %v, want 4 words", term.args[1])
	}
	assert.String(t, term.args[1][0].(string)).Equal("return 1")
	assert.Number(t, term.args[1][1].(int)).Equal(1)
	assert.String(t, term.args[1][2].(string)).Equal("k")
	assert.String(t, term.args[1][3].(string)).Equal("v")
}

// TestEvalNonIntegerReplyIsProtocolError pins the error policy: a reply that
// does not scan into T is a real error, never the miss sentinel.
func TestEvalNonIntegerReplyIsProtocolError(t *testing.T) {
	term := &scriptTerm{replies: []any{"not-a-number"}}
	c := newScriptClient(t, term)

	_, err := Eval[int64](context.Background(), c, "return 'not-a-number'", nil).Result()
	assert.Error(t, err).NotNil()
	assert.That(t, errors.Is(err, ErrNil)).False()
}
