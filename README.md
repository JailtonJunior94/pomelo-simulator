# Pomelo Simulator

Simulador local de fluxos transacionais Pomelo com persistencia em SQLite, API HTTP de gestao, CLI operacional e selecao de customers/cartoes elegiveis em base externa.

O fluxo principal e `persist-first`:

1. cria a transacao localmente com status `Pending`
2. persiste o contexto transacional no SQLite
3. envia o payload ao provider HTTP configurado
4. consolida resposta, status final e historico

No fluxo de `purchase`, o simulador:

- busca customers elegiveis na base externa
- cria uma compra por elegivel
- reutiliza o mesmo lote quando `idempotency_key` se repete
- reaproveita o contexto original em `refund` e `reversal`

## Stack

- Go 1.24+
- SQLite via `modernc.org/sqlite`
- PostgreSQL via `pgx`
- Router HTTP com `chi`
- CLI com `cobra`

## Estrutura

```text
cmd/pomelo-sim/                         binario principal
internal/transaction/domain/            entidade, enums, erros e portas
internal/transaction/application/       use cases e orquestracao persist-first
internal/transaction/infrastructure/    sqlite, postgres, http, cli e webhook client
pkg/database/                           abstracao DBTX
pkg/httpx/                              JSON e RFC 7807
pkg/observability/                      provider noop/memoria
```

## Pre-requisitos

- Go 1.24 ou superior
- porta `8080` livre para a API local
- um provider HTTP para receber os webhooks simulados
- uma base elegivel acessivel via DSN SQL

## Configuracao

Variaveis de ambiente:

- `POMELO_PROVIDER_URL`: URL base do provider HTTP. Default: `http://localhost:8081`
- `POMELO_ELIGIBLE_DATABASE_DSN`: DSN da base externa de elegiveis. Obrigatoria
- `POMELO_ELIGIBLE_DATABASE_DRIVER`: driver SQL da base de elegiveis. Default: `pgx`

Defaults locais:

- banco SQLite: `./pomelo-simulator.db`
- API HTTP local: `http://localhost:8080`

## Makefile

Comandos disponiveis:

```bash
make tidy
make test
make lint
make check
make build
make run-http ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable"
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="list-transactions"
```

Variaveis aceitas pelo `Makefile`:

- `BIN`: nome do binario gerado. Default: `pomelo-sim`
- `PROVIDER_URL`: URL do provider HTTP
- `ELIGIBLE_DATABASE_DSN`: DSN da base externa
- `ELIGIBLE_DATABASE_DRIVER`: driver SQL da base externa
- `ARGS`: argumentos passados ao target `run-cli`

## Quick Start

### 1. Suba um provider fake local

```bash
python3 - <<'PY'
from http.server import BaseHTTPRequestHandler, HTTPServer

class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        size = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(size).decode()
        print(f"{self.path} -> {body}")
        self.send_response(202)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"status":"approved"}')

HTTPServer(("127.0.0.1", 8081), Handler).serve_forever()
PY
```

### 2. Suba a API HTTP

```bash
make run-http \
  PROVIDER_URL="http://127.0.0.1:8081" \
  ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable"
```

### 3. Crie um `purchase` pela API

```bash
curl -X POST http://localhost:8080/transactions/authorizations/purchase \
  -H 'Content-Type: application/json' \
  -d '{
    "amount": 1000,
    "currency": "BRL",
    "merchant_name": "Posto 7",
    "idempotency_key": "purchase-batch-1"
  }'
```

Resposta esperada:

```json
{
  "items": [
    {
      "id": "tx-1",
      "status": "Approved"
    }
  ]
}
```

### 4. Liste as transacoes persistidas

```bash
curl http://localhost:8080/transactions/
```

## Uso da CLI

### Purchase em lote

```bash
make run-cli \
  PROVIDER_URL="http://127.0.0.1:8081" \
  ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" \
  ARGS='authorize --type purchase --amount 1000 --currency BRL --merchant-name "Posto 7"'
```

### Comandos principais

```bash
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="authorize --type purchase --amount 1000 --currency BRL"
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="adjustment --type capture --amount 1000 --currency USD"
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="notification --event-id event-1"
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="list-transactions"
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="get-transaction <transaction-id>"
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="refund <transaction-id> --amount 300"
make run-cli ELIGIBLE_DATABASE_DSN="postgres://user:pass@127.0.0.1:5432/pomelo?sslmode=disable" ARGS="reversal <transaction-id>"
```

### Saida esperada do `authorize`

```json
{
  "items": [
    {
      "id": "8b7f6d58-8f3b-4d8a-b6a8-8f6c3dc28761",
      "status": "Approved"
    }
  ]
}
```

## API HTTP

### Endpoints

- `POST /transactions/authorizations/{type}`
- `POST /transactions/adjustments/{type}`
- `POST /transactions/v1/notifications`
- `POST /transactions/{id}/refund`
- `POST /transactions/{id}/reversal`
- `GET /transactions/`
- `GET /transactions/{id}`

### Exemplos

#### Criar adjustment

```bash
curl -X POST http://localhost:8080/transactions/adjustments/capture \
  -H 'Content-Type: application/json' \
  -d '{
    "amount": 1000,
    "currency": "USD",
    "transaction": {"id": "provider-adjustment-1"},
    "merchant": {"id": "merchant-1"},
    "card": {"id": "card-1"},
    "user": {"id": "user-1"}
  }'
```

#### Criar notification

```bash
curl -X POST http://localhost:8080/transactions/v1/notifications \
  -H 'Content-Type: application/json' \
  -d '{
    "event_id": "event-1",
    "event_detail": {"status": "approved"}
  }'
```

#### Refund parcial

```bash
curl -X POST http://localhost:8080/transactions/<transaction-id>/refund \
  -H 'Content-Type: application/json' \
  -d '{
    "amount": 300
  }'
```

#### Reversal

```bash
curl -X POST http://localhost:8080/transactions/<transaction-id>/reversal \
  -H 'Content-Type: application/json' \
  -d '{}'
```

#### Listar com filtros

```bash
curl "http://localhost:8080/transactions/?status=Approved"
curl "http://localhost:8080/transactions/?transaction_type=refund"
curl "http://localhost:8080/transactions/?operation_type=authorization"
```

#### Obter detalhe

```bash
curl http://localhost:8080/transactions/<transaction-id>
```

## Regras de negocio implementadas

- toda criacao persiste antes de chamar o provider
- `purchase` aceita apenas `amount`, `currency`, `merchant_name`, `external_id` e `idempotency_key`
- `purchase` gera um lote com uma transacao por customer elegivel retornado pela base externa
- `purchase` exige `amount` entre `500` e `500000` centavos
- `purchase` usa merchant aleatorio controlado quando `merchant_name` nao e informado
- `purchase` reaproveita o lote persistido quando `idempotency_key` se repete
- falha de persistencia impede side effect externo
- refund e reversal exigem transacao pai existente com contexto original completo
- refund e reversal reutilizam `provider_transaction_id`, `user_id` e `card_id` da compra original
- refund parcial recalcula o status da transacao pai para `PartialRefunded`
- refund integral leva a transacao pai para `Refunded`
- reversal exige transacao pai em estado reversivel
- responses nao JSON e body vazio sao normalizados para JSON persistivel

## Banco SQLite

O arquivo `pomelo-simulator.db` e criado automaticamente no diretorio atual quando o binario inicia.

Tabela principal:

- `transactions`

Campos principais:

- `id`
- `external_id`
- `parent_transaction_id`
- `root_transaction_id`
- `transaction_type`
- `operation_type`
- `provider_endpoint`
- `provider_transaction_id`
- `provider_parent_transaction_id`
- `amount`
- `currency`
- `status`
- `user_id`
- `card_id`
- `merchant_name`
- `card_last_four`
- `payload_sent`
- `response_received`
- `last_error`
- `idempotency_key`
- `attempt_count`
- `response_status_code`
- `resolved_at`
- `created_at`
- `updated_at`

## Como inspecionar o banco

Se voce tiver `sqlite3` instalado:

```bash
sqlite3 pomelo-simulator.db
```

Consultas uteis:

```sql
SELECT id, root_transaction_id, transaction_type, operation_type, status, amount, parent_transaction_id
FROM transactions
ORDER BY created_at;
```

```sql
SELECT id, provider_transaction_id, user_id, card_id, merchant_name
FROM transactions
WHERE id = '<transaction-id>';
```

## Testes

Rodar tudo:

```bash
make test
make lint
```

O projeto tem cobertura para:

- dominio
- selector PostgreSQL
- repositorio SQLite
- use cases
- adapter HTTP externo
- handlers HTTP
- comandos CLI
- integracao com SQLite + webhook fake
- E2E leve de API HTTP e CLI

## Build

```bash
make build
./pomelo-sim --help
```

## Limitações atuais

- provider de observabilidade padrao e `noop`
- nao ha middleware de autenticacao na API local
- o banco SQLite e fixo em `pomelo-simulator.db`
- payloads Pomelo foram implementados no formato minimo da V1
- nao ha retries automaticos para envio ao provider
- a selecao entre elegiveis depende integralmente dos dados disponiveis na base externa

## Desenvolvimento

Arquivos principais para evolucao:

- [main.go](/Users/jailtonjunior/Git/pomelo-simulator/cmd/pomelo-sim/main.go)
- [module.go](/Users/jailtonjunior/Git/pomelo-simulator/internal/transaction/module.go)
- [service.go](/Users/jailtonjunior/Git/pomelo-simulator/internal/transaction/application/service.go)
- [repository.go](/Users/jailtonjunior/Git/pomelo-simulator/internal/transaction/infrastructure/sqlite/repository.go)
- [router.go](/Users/jailtonjunior/Git/pomelo-simulator/internal/transaction/infrastructure/http/router.go)
- [command.go](/Users/jailtonjunior/Git/pomelo-simulator/internal/transaction/infrastructure/cli/command.go)

## Troubleshooting

### `connection refused` ao enviar webhook

Verifique se o provider configurado em `POMELO_PROVIDER_URL` esta no ar.

### `eligible database dsn is required`

Defina `POMELO_ELIGIBLE_DATABASE_DSN` ou passe `ELIGIBLE_DATABASE_DSN=...` nos targets do `Makefile`.

### `internal server error`

Inspecione `response_received` e `last_error` no SQLite para entender a falha consolidada.

### porta `8080` ocupada

O comando `serve-http` hoje sobe fixo em `:8080`. Libere a porta ou ajuste o binario.
