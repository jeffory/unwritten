package ai

import (
	"context"
	"fmt"
)

type MockProvider struct{}

func NewMockProvider() *MockProvider {
	return &MockProvider{}
}

func (p *MockProvider) Generate(ctx context.Context, messages []Message, opts *GenerateOptions) (string, error) {
	userMsg := ""
	for _, m := range messages {
		if m.Role == "user" {
			userMsg = m.Content
			break
		}
	}

	if len(userMsg) > 50 {
		userMsg = userMsg[:50] + "..."
	}

	return fmt.Sprintf(`[SCENE]
You find yourself in a mysterious place. The adventure awaits!

[CHOICES]
1. Explore the surroundings
2. Wait and observe
3. Call out for help`), nil
}

func (p *MockProvider) Name() string {
	return "mock"
}
