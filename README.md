# Maré Alerta API em Go

API escrita em Go, com banco PostgreSQL próprio.

## Estado atual

O backend tem handlers para autenticação, estabelecimentos, checklist, itens críticos, telemetria, risco, painel, alertas, ocorrências, uploads e administração do WhatsApp. O OpenAPI documenta os 53 caminhos, incluindo operações, respostas e modelos. Atualize `internal/platform/httpserver/openapi.json` quando o contrato da API mudar.

Os testes cobrem o código Go. As leituras de telemetria dependem dos dados existentes no banco. Uploads e WhatsApp ainda precisam de testes de integração; o pareamento real do WhatsApp não foi validado.

O rate limit é mantido em memória e não coordena várias réplicas. Consulte `docs/MIGRATION_STATUS.md` para os resultados e pendências da comparação.

## Executar localmente

Requer Go 1.26 e PostgreSQL disponível. Configure `DATABASE_URL` e `JWT_KEY` no ambiente. Gere a chave JWT com `openssl rand -base64 32`.

```sh
cp .env.example .env
export DATABASE_URL='postgres://postgres:password@localhost:5432/marealerta_dev?sslmode=disable'
go run ./cmd/api
```

O binário não carrega `.env` automaticamente. Exporte as variáveis necessárias antes de executar. A API encerra a inicialização se `DATABASE_URL` ou `JWT_KEY` estiverem vazias, ou se não conseguir conectar ao banco.

Endpoints disponíveis: `/`, `/health`, `/health/ready`, `/openapi.yaml`, `/v3/api-docs` e `/swagger-ui/`. O Swagger UI carrega os arquivos do CDN do Swagger UI.

Para rodar os testes:

```sh
go test ./...
```

## Executar com Docker Compose

Na pasta `mare-alerta-backend-go`, crie o arquivo `.env` e gere uma chave JWT:

```sh
cp .env.example .env
openssl rand -base64 32
# Copie o resultado para JWT_KEY no arquivo .env
docker compose up --build
```

O Compose inicia a API na porta `8080`, um PostgreSQL com banco `marealerta_go` e o serviço de migrations. O banco e o volume `postgres_go_data` são exclusivos do Go. As migrations V1–V26 são aplicadas ao banco vazio.

Confira a API em `http://localhost:8080/health` e `http://localhost:8080/health/ready`. Os arquivos enviados ficam em `./uploads`. Para parar os serviços, use `Ctrl+C`; o volume do PostgreSQL permanece.

O Compose configura `POSTGRES_*`, `JWT_*`, `CORS_ALLOWED_ORIGINS`, `ADMIN_*`, variáveis da IA, limites e diretório de uploads. Ele monta `DATABASE_URL` com o hostname Docker `postgres`. O backend Go não usa Evolution API nem suas variáveis. Os valores padrão do `.env.example` são para desenvolvimento local, não para produção.

## Migrations e dados

Os arquivos em `db/migrations/` contêm as migrations V1–V26 usadas para criar o schema da aplicação. O Compose já foi validado aplicando-as a um banco Go vazio.

O ambiente pode começar com banco vazio. Se houver necessidade de reaproveitar uma base existente, primeiro compare o schema e o histórico de migrations, defina uma baseline compatível e teste backup e restauração. Não execute as migrations sobre uma base existente antes dessa verificação.

O armazenamento do `whatsmeow` usa o schema PostgreSQL `whatsmeow`, separado das migrations da aplicação.

## Consultas com sqlc

`sqlc.yaml` define a configuração de geração. `db/query/health.sql` é a consulta piloto; novas consultas podem ser adicionadas conforme os domínios forem organizados.

Para publicar a documentação Swagger em um ambiente sem acesso externo, hospede localmente os assets que hoje são carregados pelo CDN.
