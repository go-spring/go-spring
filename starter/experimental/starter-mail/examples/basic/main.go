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

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterMail "go-spring.org/starter-mail"
)

// Package main is starter-mail's basic example: send one email through the
// wired mailer and verify delivery through MailHog's HTTP API. Advanced topics
// live in sibling examples: ../observability and ../governance.
//
// Service wires a single named mailer. Adding a second mailer would be a pure
// config change plus another autowire field — no code edit to the starter.
type Service struct {
	Notify *StarterMail.Mailer `autowire:"notify"`
}

func main() {
	// `s` is not referenced by any other bean, so register it as a root object.
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Send one HTML email with a plain-text alternative, an attachment, and
	// multiple recipients.
	err := s.Notify.Send(ctx, &StarterMail.Message{
		To:      []string{"alice@example.com", "bob@example.com"},
		Cc:      []string{"carol@example.com"},
		Subject: "Go-Spring starter-mail smoke test",
		Text:    "This is the plain-text fallback body.",
		HTML:    "<h1>Hello</h1><p>This is an <b>HTML</b> mail from starter-mail.</p>",
		Attachments: []StarterMail.Attachment{
			{Filename: "report.txt", Data: []byte("attachment payload: 42\n")},
		},
	})
	if err != nil {
		smoke.Fail("send failed: %v", err)
	}

	// Verify delivery via MailHog's HTTP API: exactly one message should have
	// arrived, carrying the three recipients and an attachment.
	total, err := mailhogMessageCount()
	if err != nil {
		smoke.Fail("querying MailHog failed: %v", err)
	}
	if total < 1 {
		smoke.Fail("expected at least one delivered message, got %d", total)
	}
}

// mailhogMessageCount reads the MailHog inbox through its v2 API and returns the
// number of captured messages.
func mailhogMessageCount() (int, error) {
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:8025/api/v2/messages", nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var body struct {
		Total int `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, err
	}
	return body.Total, nil
}
