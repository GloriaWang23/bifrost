package vertex

import (
	"context"
	"strings"

	"github.com/maximhq/bifrost/core/providers/openai"
	providerUtils "github.com/maximhq/bifrost/core/providers/utils"
	"github.com/maximhq/bifrost/core/schemas"
	"github.com/valyala/fasthttp"
)

// openAIEndpointURL keeps the transport method separate from the served model.
// Only explicitly configured endpoints take this path; existing publisher and
// tuned-Gemini routing is unchanged. No endpoint or credential state is built here.
func openAIEndpointURL(ctx *schemas.BifrostContext, key schemas.Key, endpoint *schemas.VertexEndpoint, stream bool) (string, *schemas.BifrostError) {
	if err := endpoint.Validate(); err != nil {
		return "", providerUtils.NewConfigurationError(err.Error())
	}
	project := resolveVertexProjectID(ctx, key)
	region := resolveVertexRegion(ctx, key)
	if project == "" || region == "" {
		return "", providerUtils.NewConfigurationError("project ID and region are required for a Vertex custom endpoint")
	}
	if !vertexRegionRe.MatchString(region) || region == "global" || region == "us" || region == "eu" {
		return "", providerUtils.NewConfigurationError("a Vertex custom endpoint requires a regional location such as us-west1")
	}
	project, err := providerUtils.EscapeResourceID(project, "project_id")
	if err != nil {
		return "", err
	}
	if endpoint.Method == schemas.VertexEndpointChatCompletions {
		return getVertexEndpointURL(region, "v1beta1", project, endpoint.EndpointID+"/chat/completions", ""), nil
	}
	suffix := ":rawPredict"
	if stream {
		suffix = ":streamRawPredict"
	}
	return getVertexEndpointURL(region, "v1", project, endpoint.EndpointID, suffix), nil
}

func (provider *VertexProvider) openAIEndpointAuth(key schemas.Key) (map[string]string, *schemas.BifrostError) {
	if key.VertexKeyConfig == nil {
		return nil, providerUtils.NewConfigurationError("vertex key config is required")
	}
	source, err := provider.getAuthTokenSource(key)
	if err != nil {
		return nil, providerUtils.NewBifrostOperationError("error creating auth token source", err)
	}
	token, err := source.Token()
	if err != nil {
		provider.removeVertexClient(key)
		return nil, providerUtils.NewBifrostOperationError("error getting token", err)
	}
	return map[string]string{"Authorization": "Bearer " + token.AccessToken}, nil
}

// openAIEndpointError handles errors from both the Vertex front door and the
// model container, preserving the existing credential eviction on 401/403.
func (provider *VertexProvider) openAIEndpointError(key schemas.Key) openai.ErrorConverter {
	return func(resp *fasthttp.Response) *schemas.BifrostError {
		if resp.StatusCode() == fasthttp.StatusUnauthorized || resp.StatusCode() == fasthttp.StatusForbidden {
			provider.removeVertexClient(key)
		}
		return parseVertexError(resp)
	}
}

func (provider *VertexProvider) openAIChatCompletion(ctx *schemas.BifrostContext, key schemas.Key, request *schemas.BifrostChatRequest, endpoint *schemas.VertexEndpoint) (*schemas.BifrostChatResponse, *schemas.BifrostError) {
	url, err := openAIEndpointURL(ctx, key, endpoint, false)
	if err != nil {
		return nil, err
	}
	headers, err := provider.openAIEndpointAuth(key)
	if err != nil {
		return nil, err
	}
	return openai.HandleOpenAIChatCompletionRequest(
		ctx, provider.client, url, request, headers, provider.networkConfig.ExtraHeaders,
		providerUtils.ShouldSendBackRawRequest(ctx, provider.sendBackRawRequest),
		providerUtils.ShouldSendBackRawResponse(ctx, provider.sendBackRawResponse),
		provider.GetProviderKey(), nil, provider.openAIEndpointError(key), nil, provider.logger,
	)
}

func (provider *VertexProvider) openAIChatCompletionStream(ctx *schemas.BifrostContext, postHookRunner schemas.PostHookRunner, postHookSpanFinalizer func(context.Context), key schemas.Key, request *schemas.BifrostChatRequest, endpoint *schemas.VertexEndpoint) (chan *schemas.BifrostStreamChunk, *schemas.BifrostError) {
	url, err := openAIEndpointURL(ctx, key, endpoint, true)
	if err != nil {
		return nil, err
	}
	headers, err := provider.openAIEndpointAuth(key)
	if err != nil {
		return nil, err
	}
	return openai.HandleOpenAIChatCompletionStreaming(
		ctx, provider.streamingClient, url, request, headers, provider.networkConfig.ExtraHeaders,
		provider.networkConfig.StreamIdleTimeoutInSeconds,
		providerUtils.ShouldSendBackRawRequest(ctx, provider.sendBackRawRequest),
		providerUtils.ShouldSendBackRawResponse(ctx, provider.sendBackRawResponse),
		provider.GetProviderKey(), postHookRunner, nil, nil, provider.openAIEndpointError(key), nil, nil, nil,
		provider.logger, postHookSpanFinalizer,
	)
}

// isOpenAIPublisherModel reports whether model is served by the openai publisher's
// Responses endpoint (GPT-6 and later). gpt-oss stays on the openapi MaaS endpoint.
func isOpenAIPublisherModel(ctx *schemas.BifrostContext, model string) bool {
	return schemas.IsOpenAIModelFamily(ctx, model) &&
		!strings.Contains(strings.ToLower(schemas.ResolveCanonicalModel(ctx, model)), "gpt-oss")
}

// openAIPublisherURL is path under the openai publisher's OpenAI-compatible API, which
// serves /responses, /responses/{id} and /responses/compact.
func openAIPublisherURL(ctx *schemas.BifrostContext, key schemas.Key, path string) (string, *schemas.BifrostError) {
	projectID := resolveVertexProjectID(ctx, key)
	if projectID == "" {
		return "", providerUtils.NewConfigurationError("project ID is not set")
	}
	region := resolveVertexRegion(ctx, key)
	if region == "" {
		return "", providerUtils.NewConfigurationError("region is not set in key config")
	}
	return getVertexProjectLocationURL(region, "v1", projectID) + "/publishers/openai/v1" + path, nil
}

func (provider *VertexProvider) openAIPublisherResponses(ctx *schemas.BifrostContext, key schemas.Key, request *schemas.BifrostResponsesRequest) (*schemas.BifrostResponsesResponse, *schemas.BifrostError) {
	url, err := openAIPublisherURL(ctx, key, "/responses")
	if err != nil {
		return nil, err
	}
	headers, err := provider.openAIEndpointAuth(key)
	if err != nil {
		return nil, err
	}
	response, bifrostErr := openai.HandleOpenAIResponsesRequest(
		ctx, provider.client, url, request, headers, provider.networkConfig.ExtraHeaders,
		providerUtils.ShouldSendBackRawRequest(ctx, provider.sendBackRawRequest),
		providerUtils.ShouldSendBackRawResponse(ctx, provider.sendBackRawResponse),
		provider.GetProviderKey(), nil, provider.openAIEndpointError(key), nil, provider.logger,
	)
	// Report the hosted tools the converter left out, which Vertex does not run.
	if response != nil {
		if dropped, ok := ctx.Value(schemas.BifrostContextKeyDroppedUnsupportedTools).([]string); ok && len(dropped) > 0 {
			response.ExtraFields.DroppedUnsupportedTools = dropped
		}
	}
	return response, bifrostErr
}

func (provider *VertexProvider) openAIPublisherResponsesStream(ctx *schemas.BifrostContext, postHookRunner schemas.PostHookRunner, postHookSpanFinalizer func(context.Context), key schemas.Key, request *schemas.BifrostResponsesRequest) (chan *schemas.BifrostStreamChunk, *schemas.BifrostError) {
	url, err := openAIPublisherURL(ctx, key, "/responses")
	if err != nil {
		return nil, err
	}
	headers, err := provider.openAIEndpointAuth(key)
	if err != nil {
		return nil, err
	}
	return openai.HandleOpenAIResponsesStreaming(
		ctx, provider.streamingClient, url, request, headers, provider.networkConfig.ExtraHeaders,
		provider.networkConfig.StreamIdleTimeoutInSeconds,
		providerUtils.ShouldSendBackRawRequest(ctx, provider.sendBackRawRequest),
		providerUtils.ShouldSendBackRawResponse(ctx, provider.sendBackRawResponse),
		provider.GetProviderKey(), postHookRunner, nil, provider.openAIEndpointError(key), nil, nil, nil,
		provider.logger, postHookSpanFinalizer,
	)
}

// openAIPublisherCompaction compacts a conversation on the openai publisher's
// /responses/compact endpoint.
func (provider *VertexProvider) openAIPublisherCompaction(ctx *schemas.BifrostContext, key schemas.Key, request *schemas.BifrostCompactionRequest) (*schemas.BifrostCompactionResponse, *schemas.BifrostError) {
	url, err := openAIPublisherURL(ctx, key, "/responses/compact")
	if err != nil {
		return nil, err
	}
	headers, err := provider.openAIEndpointAuth(key)
	if err != nil {
		return nil, err
	}
	return openai.HandleOpenAICompactionRequest(
		ctx, provider.client, url, request, headers, provider.networkConfig.ExtraHeaders,
		providerUtils.ShouldSendBackRawRequest(ctx, provider.sendBackRawRequest),
		providerUtils.ShouldSendBackRawResponse(ctx, provider.sendBackRawResponse),
		provider.GetProviderKey(), provider.openAIEndpointError(key), provider.logger,
	)
}

// isOpenAIPublisherResponseID reports whether id names a response the openai publisher stored
// (resp_…). Gemini Interactions ids never take that form; Bifrost's generateContent responses do,
// but store nothing, so the publisher lookup is the only one that can find a resp_ id.
func isOpenAIPublisherResponseID(id string) bool {
	return strings.HasPrefix(id, "resp_")
}

// openAIPublisherResponseURL is a stored response on the openai publisher.
func openAIPublisherResponseURL(ctx *schemas.BifrostContext, key schemas.Key, responseID string) (string, *schemas.BifrostError) {
	escaped, err := providerUtils.EscapeResourceID(responseID, "response_id")
	if err != nil {
		return "", err
	}
	return openAIPublisherURL(ctx, key, "/responses/"+escaped)
}

// openAIPublisherRetrieve fetches a stored response. Vertex's front end binds no query parameters
// on this route and answers 400 to any, so include and its siblings are not forwarded.
func (provider *VertexProvider) openAIPublisherRetrieve(ctx *schemas.BifrostContext, key schemas.Key, req *schemas.BifrostResponsesRetrieveRequest) (*schemas.BifrostResponsesResponse, *schemas.BifrostError) {
	url, err := openAIPublisherResponseURL(ctx, key, req.ResponseID)
	if err != nil {
		return nil, err
	}
	headers, err := provider.openAIEndpointAuth(key)
	if err != nil {
		return nil, err
	}
	return openai.HandleOpenAIResponsesRetrieveRequest(ctx, provider.client, url, headers, provider.networkConfig.ExtraHeaders,
		providerUtils.ShouldSendBackRawRequest(ctx, provider.sendBackRawRequest),
		providerUtils.ShouldSendBackRawResponse(ctx, provider.sendBackRawResponse),
		provider.GetProviderKey(), provider.openAIEndpointError(key), provider.logger)
}

// openAIPublisherDelete deletes a stored response.
func (provider *VertexProvider) openAIPublisherDelete(ctx *schemas.BifrostContext, key schemas.Key, req *schemas.BifrostResponsesDeleteRequest) (*schemas.BifrostResponsesDeleteResponse, *schemas.BifrostError) {
	url, err := openAIPublisherResponseURL(ctx, key, req.ResponseID)
	if err != nil {
		return nil, err
	}
	headers, err := provider.openAIEndpointAuth(key)
	if err != nil {
		return nil, err
	}
	return openai.HandleOpenAIResponsesDeleteRequest(ctx, provider.client, url, headers, provider.networkConfig.ExtraHeaders,
		providerUtils.ShouldSendBackRawRequest(ctx, provider.sendBackRawRequest),
		providerUtils.ShouldSendBackRawResponse(ctx, provider.sendBackRawResponse),
		provider.GetProviderKey(), provider.openAIEndpointError(key), provider.logger)
}
