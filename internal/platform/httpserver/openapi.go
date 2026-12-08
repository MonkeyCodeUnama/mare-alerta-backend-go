package httpserver

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// The path inventory mirrors the Java API contract for every route currently
// implemented by Go. DTO schemas and endpoint-specific response codes remain
// intentionally generic until their contract tests are completed.
var compatibilityOpenAPIOperations = map[string][]string{
	"/itens-criticos/{id}":                       {"get", "put", "delete"},
	"/itemcritico/{id}":                          {"get", "put", "delete"},
	"/estabelecimentos/{id}":                     {"get", "put"},
	"/estabelecimento/{id}":                      {"get", "put"},
	"/checklists/{id}":                           {"get", "put", "delete"},
	"/telemetria/sincronizar":                    {"post"},
	"/ocorrencias":                               {"get", "post"},
	"/ocorrencias/{ocorrenciaId}/fotos":          {"post"},
	"/itemcritico":                               {"get", "post"},
	"/itens-criticos/registrar":                  {"post"},
	"/itens-criticos":                            {"get", "post"},
	"/itemcritico/registrar":                     {"post"},
	"/checklists/registrar":                      {"post"},
	"/checklists":                                {"get", "post"},
	"/checklists/gerar-padrao":                   {"post"},
	"/auth/registro":                             {"post"},
	"/auth/refresh":                              {"post"},
	"/auth/login":                                {"post"},
	"/alertas":                                   {"get", "post"},
	"/alertas/bairro":                            {"post"},
	"/admin/whatsapp/test":                       {"post"},
	"/admin/whatsapp/reconnect":                  {"post"},
	"/admin/whatsapp/disconnect":                 {"post"},
	"/admin/whatsapp/connect":                    {"post"},
	"/checklists/{id}/toggle":                    {"patch"},
	"/checklists/{id}/concluir":                  {"patch"},
	"/admin/whatsapp/settings":                   {"patch"},
	"/telemetria/historico":                      {"get"},
	"/telemetria/grafico":                        {"get"},
	"/telemetria/dashboard":                      {"get"},
	"/risco/bairros":                             {"get"},
	"/risco/atual":                               {"get"},
	"/painel/resumo":                             {"get"},
	"/ocorrencias/{ocorrenciaId}/fotos/{fotoId}": {"get"},
	"/ocorrencias/{id}":                          {"get"},
	"/ocorrencias/protocolo/{protocolo}":         {"get"},
	"/itens-criticos/listar":                     {"get"},
	"/itemcritico/listar":                        {"get"},
	"/estabelecimentos/me":                       {"get"},
	"/estabelecimento/me":                        {"get"},
	"/estabelecimentos":                          {"get"},
	"/estabelecimento":                           {"get"},
	"/checklists/resumo":                         {"get"},
	"/checklists/listar":                         {"get"},
	"/auth/verificar-email":                      {"get"},
	"/auth/me":                                   {"get"},
	"/alertas/{id}":                              {"get"},
	"/alertas/{id}/envios-whatsapp":              {"get"},
	"/admin/whatsapp/status":                     {"get"},
	"/admin/whatsapp/qr":                         {"get"},
	"/admin/whatsapp/history":                    {"get"},
	"/admin/whatsapp/envios":                     {"get"},
	"/admin/whatsapp/configuracao":               {"get"},
}

func (s *Server) openapiJSON(w http.ResponseWriter, _ *http.Request) {
	paths := make(map[string]any, len(compatibilityOpenAPIOperations))
	for path, methods := range compatibilityOpenAPIOperations {
		pathItem := make(map[string]any, len(methods)+1)
		if parameters := openAPIPathParameters(path); len(parameters) > 0 {
			pathItem["parameters"] = parameters
		}
		for _, method := range methods {
			operation := map[string]any{
				"operationId": method + strings.NewReplacer("/", "_", "{", "", "}", "").Replace(path),
				"summary":     fmt.Sprintf("%s %s", strings.ToUpper(method), path),
				"responses": map[string]any{
					"default": map[string]string{"description": "Resposta da operação"},
				},
			}
			if isPublicOpenAPIOperation(path, method) {
				operation["security"] = []any{}
			}
			pathItem[method] = operation
		}
		paths[path] = pathItem
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"openapi": "3.0.3",
		"info": map[string]string{
			"title":       "Maré Alerta API",
			"version":     "0.1.0",
			"description": "Inventário de rotas implementadas no backend Go; esquemas de DTO e respostas específicas ainda estão em validação.",
		},
		"servers":  []map[string]string{{"url": "/"}},
		"security": []map[string][]string{{"bearerAuth": {}}},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]string{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"},
			},
		},
		"paths": paths,
	})
}

func completeOpenAPIYAML() []byte {
	base, components, found := strings.Cut(openAPISpec, "\ncomponents:\n")
	if !found {
		return []byte(openAPISpec)
	}
	paths := make([]string, 0, len(compatibilityOpenAPIOperations))
	for path := range compatibilityOpenAPIOperations {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var spec strings.Builder
	spec.WriteString(base)
	for _, path := range paths {
		if strings.Contains(base, "\n  "+path+":") {
			continue
		}
		spec.WriteString("\n  ")
		spec.WriteString(path)
		spec.WriteString(":\n")
		parameters := openAPIPathParameters(path)
		if len(parameters) > 0 {
			spec.WriteString("    parameters:\n")
		}
		for _, parameter := range parameters {
			item := parameter.(map[string]any)
			name := item["name"].(string)
			schema := item["schema"].(map[string]any)
			fmt.Fprintf(&spec, "      - in: path\n        name: %s\n        required: true\n        schema: { type: %s", name, schema["type"])
			if format, ok := schema["format"]; ok {
				fmt.Fprintf(&spec, ", format: %s", format)
			}
			spec.WriteString(" }\n")
		}
		for _, method := range compatibilityOpenAPIOperations[path] {
			fmt.Fprintf(&spec, "    %s:\n      summary: %s\n", method, strings.ToUpper(method)+" "+path)
			if isPublicOpenAPIOperation(path, method) {
				spec.WriteString("      security: []\n")
			} else {
				spec.WriteString("      security: [{ bearerAuth: [] }]\n")
			}
			spec.WriteString("      responses:\n        default: { description: Resposta da operação }\n")
		}
	}
	spec.WriteString("\ncomponents:\n")
	spec.WriteString(components)
	return []byte(spec.String())
}

func openAPIPathParameters(path string) []any {
	var parameters []any
	for remainder := path; ; {
		open := strings.IndexByte(remainder, '{')
		if open < 0 {
			break
		}
		closeOffset := strings.IndexByte(remainder[open+1:], '}')
		if closeOffset < 0 {
			break
		}
		name := remainder[open+1 : open+1+closeOffset]
		schema := map[string]any{"type": "string"}
		if strings.HasSuffix(strings.ToLower(name), "id") {
			schema = map[string]any{"type": "integer", "format": "int64"}
		}
		parameters = append(parameters, map[string]any{
			"name": name, "in": "path", "required": true, "schema": schema,
		})
		remainder = remainder[open+1+closeOffset+1:]
	}
	return parameters
}

func isPublicOpenAPIOperation(path, method string) bool {
	if path == "/telemetria/sincronizar" || strings.HasPrefix(path, "/telemetria/") || strings.HasPrefix(path, "/risco/") {
		return true
	}
	if strings.HasPrefix(path, "/auth/") && path != "/auth/me" {
		return true
	}
	return (path == "/alertas" || strings.HasPrefix(path, "/alertas/")) && method == "get"
}
