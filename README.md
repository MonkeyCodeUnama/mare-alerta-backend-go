# Maré Alerta Backend Go

Implementação independente em Go. Esta pasta **não foi inicializada como repositório Git** e não possui remoto configurado. O backend Java permanece intacto.

## Estado da migração

Migração em andamento: `net/http`, `pgx`, autenticação JWT, cadastro, perfil de estabelecimento, checklist e itens críticos. Ainda não é substituto funcional da API Java; telemetria, risco, alertas, ocorrências, WhatsApp, uploads, rate limit e equivalência integral do contrato permanecem pendentes.

| Marco | Estado |
|---|---|
| Base Go + PostgreSQL/health | Implementado |
| Estrutura de sqlc e query inicial | Configurada |
| Histórico Flyway V1–V26 | Compose aplica em banco local descartável; existente pendente |
| Estratégia de transição em banco existente | Pendente de auditoria/cópia do banco |
| Auth JWT + bootstrap ADMIN | Implementado; falta teste comparativo com tokens Java |
| Estabelecimento, checklist, itens críticos | Implementação inicial; falta suíte de contrato e revisão de regras |
| Alertas, telemetria, risco, ocorrências, uploads | Pendente |
| WhatsApp com whatsmeow e schema dedicado | Pendente |
| Rate limit e segurança operacional | Pendente |
| whatsmeow, uploads e comparação de recursos | Pendente |

## Executar localmente

Requer Go 1.23+ e PostgreSQL já disponível:

```sh
cp .env.example .env
export DATABASE_URL='postgres://postgres:password@localhost:5432/marealerta_dev?sslmode=disable'
go run ./cmd/api
```

Endpoints de base: `/`, `/health`, `/health/ready`, `/openapi.yaml` e `/swagger-ui/`. O processo falha no startup se não conseguir conectar ao PostgreSQL.

```sh
go test ./...
```

## Executar com Docker Compose

Na pasta `mare-alerta-backend-go`:

```sh
docker compose up --build
```

Isso inicia um PostgreSQL isolado (`marealerta_go`) e a API na porta `8080`. Não conecta nem altera o banco do backend Java. Teste com `curl http://localhost:8080/health` e `curl http://localhost:8080/health/ready`; Swagger UI fica em `http://localhost:8080/swagger-ui/`. Para parar, use `Ctrl+C`; os dados locais persistem no volume `postgres_go_data`.

O Compose aplica as migrations V1–V26 ao banco isolado, validando o caminho de banco vazio. Não conecta nem migra o banco Java existente.

## Migrations

Arquivos em `db/migrations/` são cópias das migrations Java; os originais não foram modificados. Antes de rodar `golang-migrate`, é obrigatório:

1. comparar os arquivos copiados com V1–V26 e testar a aplicação completa em banco descartável (Compose);
2. inspecionar `flyway_schema_history` e o schema real de uma cópia do banco existente;
3. definir explicitamente versão e checksum de baseline, sem reaplicar DDL;
4. documentar backup e recuperação.

**Não execute migrations em banco existente** até completar essa validação. `whatsmeow` deve possuir schema dedicado e lifecycle separado das migrations da aplicação.

## Geração sqlc

`sqlc.yaml` marca o limite entre consultas SQL e acesso a dados. `db/query/health.sql` é apenas a consulta piloto; a geração do restante do código começa quando houver queries dos domínios migrados.

O Swagger UI usa os assets distribuídos pelo CDN do Swagger UI. Para implantação sem acesso externo, hospede esses assets localmente antes de publicar a documentação.
