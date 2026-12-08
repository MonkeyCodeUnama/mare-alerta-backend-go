# Estado da implementação Go

Este documento registra o que foi observado ao comparar o backend Go com o contrato Java. Os resultados locais não equivalem a um aceite de compatibilidade em produção.

## Contrato Java observado

- API REST em JSON, na porta `8080`, com autenticação JWT Bearer.
- As rotas públicas incluem `GET /`, `/swagger-ui/**`, `/v3/api-docs/**`, `/auth/**`, `/telemetria/**`, `/risco/**` e `/uploads/**`. `GET /alertas/**` também é público; `POST /alertas/**` exige ADMIN.
- `/admin/whatsapp/**` exige ADMIN. `/painel/**` e as demais rotas exigem autenticação.
- CORS é configurado por `CORS_ALLOWED_ORIGINS`. O rate limit padrão é 180 tokens por 60 segundos.
- Erros incluem `timestamp`, `status`, `error`, `message` e `path`. Falhas de autenticação retornam 401.
- Fotos são enviadas por `POST /ocorrencias/{ocorrenciaId}/fotos` e servidas em `/uploads/**`.
- O banco usa PostgreSQL 16 e Flyway V1–V26. O Java também mantém o schema `evolution`.
- As integrações do Java incluem Open-Meteo, o serviço de previsão de chuva/IA e Evolution API. O Go usa `whatsmeow` com armazenamento no schema `whatsmeow`; o pareamento real ainda não foi testado.

## Rotas observadas no Java

| Domínio | Rotas |
|---|---|
| Auth | `POST /auth/login`, `/registro`, `/refresh`; `GET /auth/verificar-email`, `/me` |
| Estabelecimento | `/estabelecimento` e alias `/estabelecimentos`; `/me`, `/{id}` |
| Checklist | `/checklists`, `/listar`, `/registrar`, `/resumo`, `/{id}`, `/{id}/toggle`, `/{id}/concluir`, `/gerar-padrao` |
| Itens críticos | `/itemcritico` e alias `/itens-criticos`; `/listar`, `/registrar`, `/{id}` |
| Telemetria | `/telemetria/dashboard`, `/grafico`, `/sincronizar`, `/historico` |
| Risco e painel | `/risco/atual`, `/risco/bairros`, `/painel/resumo` |
| Ocorrências | `/ocorrencias`, `/{id}`, `/protocolo/{protocolo}`, `/{id}/fotos`, `/{id}/fotos/{fotoId}` |
| Alertas | `/alertas`, `/bairro`, `/{id}`, `/{id}/envios-whatsapp` |
| WhatsApp admin | `/admin/whatsapp/{status,qr,configuracao,history,envios,connect,reconnect,disconnect,test,settings}` |

O arquivo OpenAPI do Go registra os 53 caminhos e métodos, com tags, resumos, parâmetros, respostas e modelos de dados.

## Implementação Go e verificações

Há handlers para health, autenticação, estabelecimentos, checklist, itens críticos, telemetria, risco, painel, alertas, ocorrências com upload e administração do WhatsApp. A autenticação confere o usuário no PostgreSQL, separa tokens `ACCESS` e `REFRESH` e usa BCrypt para aceitar hashes do Java.

O rate limit é mantido em memória. Com várias réplicas, cada processo controla seus próprios limites.

Comparações locais pontuais confirmaram:

- Cadastro cria os itens padrão de checklist por segmento; gerar os mesmos itens novamente não duplica registros.
- `POST /ocorrencias {}` retorna `201` com status `RASCUNHO` nos dois backends.
- IDs inexistentes de checklist retornam `400` nos casos testados. Falhas de autorização ADMIN também coincidiram nos endpoints testados.
- O dashboard Go inclui os aliases encontrados na resposta Java.
- O gráfico usa uma janela de 24 horas no horário local de Belém e serializa `dataHora` sem sufixo de fuso. Na comparação, os dois lados retornaram 13 previsões. As leituras observadas foram diferentes porque os bancos e as sincronizações são independentes.

Essas verificações não cobrem todos os DTOs, validações, status HTTP ou permissões. Os testes atuais são principalmente testes Go, não uma suíte automatizada de contrato contra o Java. Uploads e envio de alertas precisam de testes de integração. O pareamento WhatsApp exige um dispositivo e não foi realizado.

## Execução no servidor

O frontend usa `PUBLIC_API_BASE_URL` no momento do build. `localhost` só funciona quando o navegador e a API estão na mesma máquina.

O domínio público usado anteriormente, `ma-api.andr3dav1d.dev`, estava associado ao app Java. Para servir a API Go, configure um endereço público, TLS e CORS para o domínio do frontend. O plano atual é remover os projetos anteriores e iniciar o Go sem importar os dados Java; portanto, não há migração de dados Java prevista.

Antes de abrir o serviço aos usuários, valide os fluxos usados no ambiente do servidor e confira a configuração de banco, uploads, serviço de IA e segredos. O Swagger UI depende de assets servidos por CDN; hospede-os localmente se o servidor não tiver acesso externo.

## Banco de dados

As migrations V1–V26 foram copiadas para `db/migrations/` e comparadas byte a byte com os arquivos Java. O Compose aplicou o histórico completo a um banco Go vazio. Não foi verificada uma baseline sobre o banco Java existente; essa operação não faz parte do plano atual.

O schema `whatsmeow` tem ciclo de vida separado das migrations da aplicação.
