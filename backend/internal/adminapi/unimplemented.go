package adminapi

import (
	"context"

	"tekmapayamak/internal/adminapi/coreapi"
)

func (s *Server) ListTemplates(ctx context.Context, request coreapi.ListTemplatesRequestObject) (coreapi.ListTemplatesResponseObject, error) {
	return nil, notImplemented()
}

func (s *Server) CreateTemplate(ctx context.Context, request coreapi.CreateTemplateRequestObject) (coreapi.CreateTemplateResponseObject, error) {
	return nil, notImplemented()
}

func (s *Server) GetTemplate(ctx context.Context, request coreapi.GetTemplateRequestObject) (coreapi.GetTemplateResponseObject, error) {
	return nil, notImplemented()
}

func (s *Server) DecideTemplate(ctx context.Context, request coreapi.DecideTemplateRequestObject) (coreapi.DecideTemplateResponseObject, error) {
	return nil, notImplemented()
}

func (s *Server) DeleteTemplateProviderRef(ctx context.Context, request coreapi.DeleteTemplateProviderRefRequestObject) (coreapi.DeleteTemplateProviderRefResponseObject, error) {
	return nil, notImplemented()
}

func (s *Server) SetTemplateProviderRef(ctx context.Context, request coreapi.SetTemplateProviderRefRequestObject) (coreapi.SetTemplateProviderRefResponseObject, error) {
	return nil, notImplemented()
}
