# Auditoria inicial e status da migração

Este documento registra o que foi confirmado no código Java e o que ainda precisa ser medido/verificado. Não representa aceite de equivalência.

## Contrato e segurança observados

- API REST JSON, porta `8080`; JWT Bearer stateless.
- `GET /`, `/swagger-ui/**`, `/v3/api-docs/**`, `/auth/**`, `/telemetria/**`, `/risco/**`, `/uploads/**` são públicos; `GET /alertas/**` também. `POST /alertas/**` é ADMIN.
- `/admin/whatsapp/**` requer ADMIN; `/painel/**` autenticado; demais rotas autenticadas.
- CORS configurável por `CORS_ALLOWED_ORIGINS`; rate limit configurável (padrão 180 tokens/60s).
- Erros possuem `timestamp`, `status`, `error`, `message`, `path`. Erros de autenticação na cadeia de segurança respondem 401.
- Upload de fotos em `POST /ocorrencias/{ocorrenciaId}/fotos`, arquivos servidos sob `/uploads/**`.
- PostgreSQL 16, migrations Flyway V1–V26; schemas `public` (aplicação) e `evolution` (Evolution).
- Integrações de saída encontradas: Open-Meteo, serviço de previsão de chuva/IA e Evolution API. O WhatsApp atual é REST para uma instância; `whatsmeow` não está implementado.

## Mapa inicial de rotas

| Domínio | Rotas observadas no backend Java |
|---|---|
| Auth | `POST /auth/login`, `/registro`, `/refresh`; `GET /auth/verificar-email`, `/me` |
| Estabelecimento | `/estabelecimento` e alias `/estabelecimentos`; `/me`, `/{id}` |
| Checklist | `/checklists`, `/listar`, `/registrar`, `/resumo`, `/{id}`, `/{id}/toggle`, `/{id}/concluir`, `/gerar-padrao` |
| Itens críticos | `/itemcritico` e alias `/itens-criticos`; `/listar`, `/registrar`, `/{id}` |
| Telemetria | `/telemetria/dashboard`, `/grafico`, `/sincronizar`, `/historico` |
| Risco/Painel | `/risco/atual`, `/risco/bairros`, `/painel/resumo` |
| Ocorrências | `/ocorrencias`, `/{id}`, `/protocolo/{protocolo}`, `/{id}/fotos`, `/{id}/fotos/{fotoId}` |
| Alertas | `/alertas`, `/bairro`, `/{id}`, `/{id}/envios-whatsapp` |
| WhatsApp admin | `/admin/whatsapp/{status,qr,configuracao,history,envios,connect,reconnect,disconnect,test,settings}` |

Este mapa é extraído dos controllers e filtros atuais; deve ser ampliado com DTOs, códigos de status, validações e testes de contrato ao migrar cada módulo. OpenAPI completo atual é servido pelo Springdoc, mas não está versionado como contrato estático.

## Estado da implementação Go

- Implementados: health, autenticação (login/registro/refresh/verificação de e-mail/me), bootstrap ADMIN via `ADMIN_EMAIL`/`ADMIN_PASSWORD`, perfil de estabelecimento (consulta/atualização), checklist (CRUD/status/resumo/geração básica) e itens críticos (CRUD).
- Autorização JWT valida o usuário contra PostgreSQL e separa `ACCESS`/`REFRESH`; BCrypt é usado para compatibilidade com hashes Java.
- Ainda pendentes: equivalência completa de validações e DTOs, templates completos de checklist por tipo de negócio, rate limit, telemetria, risco/IA, alertas/WhatsApp, ocorrências e upload.
- O OpenAPI precisa ser expandido por rota e DTO. Os handlers Go ainda precisam de testes de contrato automatizados contra fixtures/saídas Java.

## Linha de base e aceite

Não foi possível estabelecer métricas de memória, CPU, latência ou taxa de erro nesta auditoria estática. Antes da comparação, registrar imagem/configuração Java, limites do container, estado em repouso e carga representativa. Repetir no Go com mesma máquina, banco e carga. Critérios quantitativos devem ser aprovados pelo responsável antes da troca de tráfego.

## Migrations e dados

As 26 migrations foram copiadas sem edição para `db/migrations/` com sufixo `.up.sql`. Nenhuma migration foi executada. Não há confirmação do histórico Flyway nem acesso a uma cópia do banco para testar a baseline. Banco existente é bloqueio explícito para rollout até haver comparação de schema/checksum e plano de recuperação.
