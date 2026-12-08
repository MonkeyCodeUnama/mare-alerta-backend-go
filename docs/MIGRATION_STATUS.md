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
- Integrações encontradas no Java: Open-Meteo, serviço de previsão de chuva/IA e Evolution API. O Go agora usa `whatsmeow` com armazenamento isolado no schema PostgreSQL `whatsmeow`; isso não foi validado com pareamento real.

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

- Handlers presentes: health, autenticação, estabelecimento, checklist, itens críticos, telemetria, risco, painel, alertas, ocorrências/upload e WhatsApp admin.
- Autorização JWT valida o usuário contra PostgreSQL e separa `ACCESS`/`REFRESH`; BCrypt é usado para compatibilidade com hashes Java.
- Rate limit em memória está implementado; não equivale a um limitador distribuído em múltiplas réplicas.
- Presença de handlers não significa equivalência confirmada. Cadastro Go cria os templates de checklist por segmento na mesma transação, e `/ocorrencias` aplica data/hora/status padrão quando omitidos; ambos passaram por validação local pontual. Risco/IA também foi comparado em uma execução. IDs inexistentes de checklist e negação de acesso ADMIN foram alinhados aos status Java observados. O dashboard agora expõe os aliases Java; as rotas OpenAPI `/v3/api-docs` e `/openapi.yaml` listam os 53 caminhos do contrato Java, embora os esquemas DTO e respostas específicas do inventário Go ainda sejam genéricos. Ainda é necessário ampliar os testes de contrato para DTOs, validações, semântica/status HTTP e permissões contra Java.
- `whatsmeow`, uploads locais e envio de alertas precisam de teste de integração. O pareamento requer dispositivo WhatsApp. O OpenAPI ainda não documenta todos os endpoints/DTOs implementados.
- Não há testes de contrato automatizados contra fixtures/saídas Java; os testes Go atuais são insuficientes para aceite de migração.

## Frontend e rollout

- O frontend estático incorpora `PUBLIC_API_BASE_URL` durante o build. `http://localhost:8080` é válido apenas para um navegador na mesma máquina da API.
- O domínio público atualmente usado (`ma-api.andr3dav1d.dev`) está associado ao app Java no Coolify. Não foi identificado app Go/domínio público; portanto, não trocar o frontend de produção para Go até provisionar uma URL pública própria, TLS e CORS, testar os fluxos principais e definir rollback para a API Java.
- O gráfico Go usa a janela de 24 horas na hora local de Belém, como Java, e serializa `dataHora` sem sufixo de fuso. No ambiente comparado, ambos retornaram 13 previsões; as leituras observadas diferem (Java 3, Go 2) porque os bancos/sincronizações são independentes.

## Linha de base e aceite

Não foi possível estabelecer métricas de memória, CPU, latência ou taxa de erro. A readiness e a compilação local não comprovam equivalência funcional. Antes da comparação, registrar imagem/configuração Java, limites do container, estado em repouso e carga representativa. Repetir no Go com mesma máquina, banco e carga. Critérios quantitativos devem ser aprovados pelo responsável antes da troca de tráfego.

## Migrations e dados

As 26 migrations foram copiadas sem edição para `db/migrations/` com sufixo `.up.sql`; os arquivos foram comparados byte a byte com V1–V26. O Compose aplicou com sucesso o histórico completo no banco local isolado. Não há confirmação do histórico Flyway nem acesso a uma cópia do banco existente para testar a baseline. Banco existente é bloqueio explícito para rollout até haver comparação de schema/checksum e plano de recuperação.
