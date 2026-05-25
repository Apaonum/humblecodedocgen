package scenario

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"

	"github.com/cucumber/godog"
)

func (s *scenario) iHaveAGotenbergContainerWithApiKeyAuthEnabledAndKey(ctx context.Context, key string) error {
	env := map[string]string{
		"API_ENABLE_API_KEY": "true",
		"GOTENBERG_API_KEYS": key,
	}
	n, c, err := startGotenbergContainer(ctx, env)
	if err != nil {
		return fmt.Errorf("create Gotenberg container with API key auth: %w", err)
	}
	s.gotenbergContainerNetwork = n
	s.gotenbergContainer = c
	return nil
}

func (s *scenario) iHaveAGotenbergContainerWithApiKeyAuthEnabledAndKeyAndDebugRouteEnabled(ctx context.Context, key string) error {
	env := map[string]string{
		"API_ENABLE_API_KEY":     "true",
		"GOTENBERG_API_KEYS":     key,
		"API_ENABLE_DEBUG_ROUTE": "true",
	}
	n, c, err := startGotenbergContainer(ctx, env)
	if err != nil {
		return fmt.Errorf("create Gotenberg container with API key auth and debug route: %w", err)
	}
	s.gotenbergContainerNetwork = n
	s.gotenbergContainer = c
	return nil
}

func (s *scenario) iMakeARequestToGotenbergWithSingleHeader(ctx context.Context, method, endpoint, headerName, headerValue string) error {
	if s.gotenbergContainer == nil {
		return fmt.Errorf("no Gotenberg container")
	}

	base, err := containerHttpEndpoint(ctx, s.gotenbergContainer, "3000")
	if err != nil {
		return fmt.Errorf("get container HTTP endpoint: %w", err)
	}

	headers := map[string]string{
		headerName: headerValue,
	}

	resp, err := doRequest(method, fmt.Sprintf("%s%s", base, endpoint), headers, nil)
	if err != nil {
		return fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response body: %w", err)
	}

	s.resp = httptest.NewRecorder()
	s.resp.Code = resp.StatusCode
	for key, values := range resp.Header {
		for _, v := range values {
			s.resp.Header().Add(key, v)
		}
	}
	_, err = s.resp.Body.Write(body)
	if err != nil {
		return fmt.Errorf("write response body: %w", err)
	}

	return nil
}

// RegisterApiKeyAuthSteps registers the step definitions for API key auth scenarios.
func RegisterApiKeyAuthSteps(ctx *godog.ScenarioContext, s *scenario) {
	ctx.Given(
		`^I have a Gotenberg container with API key auth enabled and key "([^"]*)"$`,
		s.iHaveAGotenbergContainerWithApiKeyAuthEnabledAndKey,
	)
	ctx.Given(
		`^I have a Gotenberg container with API key auth enabled and key "([^"]*)" and debug route enabled$`,
		s.iHaveAGotenbergContainerWithApiKeyAuthEnabledAndKeyAndDebugRouteEnabled,
	)
	ctx.When(
		`^I make a "(GET|HEAD|POST)" request to Gotenberg at the "([^"]*)" endpoint with the "([^"]*)" header set to "([^"]*)"$`,
		s.iMakeARequestToGotenbergWithSingleHeader,
	)
}
