package assistant

import (
	"bytes"
	"context"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func TestValidateImages(t *testing.T) {
	png := []byte("pngdata")
	if err := ValidateImages([]ai.ImageAttachment{{MIME: "image/png", Data: png}}); err != nil {
		t.Fatalf("valid image rejected: %v", err)
	}
	if err := ValidateImages([]ai.ImageAttachment{{MIME: "image/svg+xml", Data: png}}); err == nil {
		t.Fatal("SVG accepted")
	}
	if err := ValidateImages([]ai.ImageAttachment{{MIME: "image/jpeg", Data: bytes.Repeat([]byte{1}, MaxImageBytes+1)}}); err == nil {
		t.Fatal("oversized image accepted")
	}
	if err := ValidateImages(make([]ai.ImageAttachment, MaxImagesPerMessage+1)); err == nil {
		t.Fatal("too many images accepted")
	}
}

func TestStreamMessageWithImagesSendsImagesWithoutPersistingThem(t *testing.T) {
	store := newMemoryStore()
	provider := &fakeProvider{responses: []func(context.Context, ai.ChatRequest, func(ai.StreamEvent) error) error{
		func(_ context.Context, req ai.ChatRequest, emit func(ai.StreamEvent) error) error {
			found := false
			for _, message := range req.Messages {
				if message.Role == "user" && len(message.Images) == 1 && string(message.Images[0].Data) == "pngdata" {
					found = true
				}
			}
			if !found {
				t.Errorf("provider request did not contain the image: %+v", req.Messages)
			}
			if err := emit(ai.StreamEvent{Type: ai.EventDelta, Text: "I see the image."}); err != nil {
				return err
			}
			return emit(ai.StreamEvent{Type: ai.EventDone})
		},
	}}
	service := newAssistantTestService(store, provider, EmptyTools{})
	adminID, orgID := uuid.New(), uuid.New()
	conversation, _ := service.CreateConversation(context.Background(), adminID, orgID)
	var events []Event
	err := service.StreamMessageWithImages(context.Background(), adminID, orgID, conversation.ID, "what is this?", PageContext{}, []ai.ImageAttachment{{MIME: "image/png", Data: []byte("pngdata")}}, func(event Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if !hasEvent(events, "done") {
		t.Fatalf("expected done event: %+v", events)
	}
	store.mu.Lock()
	messages := append([]models.AssistantMessage(nil), store.messages[conversation.ID]...)
	store.mu.Unlock()
	for _, message := range messages {
		if bytes.Contains([]byte(message.Content), []byte("pngdata")) {
			t.Fatal("image bytes were persisted in conversation content")
		}
	}
}
