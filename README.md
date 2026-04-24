# Plataforma de Leilão Distribuído

Trabalho acadêmico da disciplina de **Sistemas Paralelos e Distribuídos** — implementação de uma plataforma de leilões eletrônicos em **Go (Golang)** usando comunicação TCP com TLS, goroutines e protocolo de mensagens em texto simples.

---

## Sumário

- [Visão Geral](#visão-geral)
- [Estrutura do Projeto](#estrutura-do-projeto)
- [Requisitos](#requisitos)
- [Como Executar](#como-executar)
- [Protocolo de Comunicação](#protocolo-de-comunicação)
- [Usuários Cadastrados](#usuários-cadastrados)
- [Comandos do Operador](#comandos-do-operador)
- [Persistência](#persistência)
- [Conceitos Técnicos](#conceitos-técnicos)
- [Checklist de Entrega](#checklist-de-entrega)

---

## Visão Geral

O sistema é composto por dois binários independentes:

| Binário | Arquivo | Papel |
|---|---|---|
| Servidor | `servidor.go` | Gerencia o estado do leilão, autentica clientes e faz broadcast dos lances |
| Cliente | `cliente.go` | Conecta ao servidor, autentica e envia lances pelo terminal |

A comunicação é feita via **TCP com TLS** (certificado autoassinado gerado em memória na inicialização do servidor). As mensagens trafegam como texto simples separado por `\n`, lidas com `bufio.Scanner`.

---

## Estrutura do Projeto

```
g1-spd/
├── README.md
└── leilao-distribuido/
    ├── go.mod
    ├── servidor.go
    └── cliente.go
```

---

## Requisitos

- [Go 1.21+](https://go.dev/dl/)
- Apenas stdlib — nenhuma dependência externa

---

## Como Executar

Abra **três terminais** e execute os comandos abaixo a partir da pasta `leilao-distribuido/`:

```bash
cd leilao-distribuido
```

### Terminal 1 — Servidor

```bash
go run servidor.go
```

O servidor inicia na porta **8080** com TLS ativo e aguarda conexões. O operador controla o leilão digitando comandos no mesmo terminal.

### Terminal 2 — Cliente Alice

```bash
go run cliente.go localhost 8080
```

Ao conectar, o cliente pede nome e senha:

```
Nome de usuário: alice
Senha: 1234
```

### Terminal 3 — Cliente Bob

```bash
go run cliente.go localhost 8080
```

```
Nome de usuário: bob
Senha: 5678
```

> Para testar em rede real, substitua `localhost` pelo IP da máquina que roda o servidor. Ex: `go run cliente.go 192.168.1.10 8080`

---

## Protocolo de Comunicação

Mensagens de texto simples separadas por `\n`. Constantes definidas no início de cada arquivo.

### Cliente → Servidor

| Mensagem | Descrição |
|---|---|
| `AUTH:nome:senha` | Autenticação ao conectar |
| `BID:valor` | Envio de um lance (ex: `BID:350.00`) |

### Servidor → Cliente

| Mensagem | Descrição |
|---|---|
| `AUTH_OK` | Autenticação aceita |
| `AUTH_FAIL` | Autenticação recusada |
| `ITEM:nome:lance_inicial` | Leilão iniciado (ex: `ITEM:Notebook Dell:200.00`) |
| `BID:autor:valor` | Novo lance registrado (broadcast para todos) |
| `WIN:vencedor:valor` | Leilão encerrado com vencedor |
| `END` | Leilão encerrado sem lances |
| `ERR:mensagem` | Erro (lance inválido, leilão inativo, etc.) |

---

## Usuários Cadastrados

Lista fixa hardcoded no servidor (`servidor.go`):

| Usuário | Senha |
|---|---|
| alice | 1234 |
| bob | 5678 |
| carol | 9012 |

---

## Comandos do Operador

O operador digita comandos diretamente no terminal onde o servidor está rodando:

### Iniciar um leilão

```
start <nome do item> <lance inicial>
```

Exemplo:

```
> start Notebook Dell 200.00
[LEILÃO] Iniciado: Notebook Dell — Lance inicial: R$ 200.00
```

### Encerrar o leilão

```
end
```

```
> end
[LEILÃO] Encerrado — Vencedor: alice com R$ 350.00
[SERVIDOR] Histórico salvo em historico_leilao_20260417_100110.txt
```

---

## Persistência

Ao encerrar o leilão, o servidor grava automaticamente um arquivo de log no diretório atual:

```
historico_leilao_TIMESTAMP.txt
```

Exemplo de conteúdo:

```
=== LEILÃO: Notebook Dell ===
Início: 2026-04-17 10:00:00
[10:00:15] alice deu lance de R$ 250.00
[10:00:42] bob deu lance de R$ 300.00
[10:01:10] alice deu lance de R$ 350.00
Encerrado: 2026-04-17 10:01:10
VENCEDOR: alice — R$ 350.00
```

---

## Conceitos Técnicos

### Goroutines

> Uma goroutine é uma thread leve gerenciada pelo runtime do Go.

O servidor dispara **uma goroutine por cliente** (`go handleClient(conn)`) para que múltiplos clientes possam enviar lances ao mesmo tempo sem se bloquear mutuamente. Uma goroutine adicional roda o `operadorLoop()` para ler comandos do terminal sem travar o loop principal de conexões.

O cliente também usa uma goroutine separada (`go lerServidor(...)`) para receber notificações do servidor enquanto o `main` continua lendo lances do teclado.

### Mutex

> `sync.Mutex` garante que apenas uma goroutine por vez acesse o estado compartilhado.

Sem o mutex, duas goroutines poderiam ler e escrever `leilao.lanceAtual` ao mesmo tempo (race condition), causando valores inconsistentes. Um único `leilao.mu` protege todo o estado do leilão: item, lance atual, vencedor, lista de clientes e histórico.

### Broadcast

> Enviar uma mensagem para todos os clientes conectados.

O servidor mantém um `map[net.Conn]string` com todas as conexões ativas. A função `broadcast()` itera sobre esse mapa e escreve a mensagem em cada conexão. Chamada sempre dentro do mutex para evitar que um cliente se conecte ou desconecte no meio do envio.

### TLS com Certificado Autoassinado

> `tls.Listen` substitui `net.Listen` — mesma API, com criptografia na camada de transporte.

O servidor gera um par de chaves ECDSA P-256 e um certificado X.509 autoassinado **em memória** na inicialização, sem precisar de arquivos em disco. O cliente conecta com `tls.Dial` e usa `InsecureSkipVerify: true` para aceitar o certificado autoassinado (aceitável em ambiente acadêmico/local).

### Protocolo Texto com `bufio.Scanner`

> Mensagens de texto simples separadas por `\n` são a forma mais simples e legível de protocolo.

`bufio.Scanner` lê uma linha por vez de forma bloqueante. Cada mensagem termina com `\n` (adicionado via `fmt.Fprintf(conn, "...\n", ...)`). Isso elimina a necessidade de delimitar tamanho de pacotes ou fazer parsing binário.

---

## Checklist de Entrega

Verificação completa de todos os requisitos da atividade contra o código implementado.

| # | Requisito | Status | Arquivo e linha |
|---|---|:---:|---|
| 1 | Servidor aceita múltiplos clientes simultaneamente via goroutines | ✅ | `servidor.go:359` — `go handleClient(conn)` |
| 2 | Servidor cadastra item de leilão com nome e lance inicial | ✅ | `servidor.go:288-297` — comando `start` no `operadorLoop()` |
| 3 | Servidor valida que novo lance é maior que o lance atual | ✅ | `servidor.go:222` — `if valor <= leilao.lanceAtual` |
| 4 | Servidor faz broadcast do novo lance para todos os clientes | ✅ | `servidor.go:238-239` — função `broadcast(msg)` |
| 5 | Servidor encerra leilão e notifica o vencedor para todos | ✅ | `servidor.go:300-322` — comando `end` + broadcast `WIN:nome:valor` |
| 6 | Servidor salva histórico completo em arquivo `.txt` ao encerrar | ✅ | `servidor.go:77-102` — função `salvarHistorico()` |
| 7 | Cliente conecta ao servidor e realiza autenticação | ✅ | `cliente.go:87-130` — `tls.Dial` + envio de `AUTH:nome:senha` |
| 8 | Cliente envia lances digitados no terminal | ✅ | `cliente.go:141-152` — loop stdin envia `BID:valor` |
| 9 | Cliente exibe notificações em tempo real via goroutine separada | ✅ | `cliente.go:138` — `go lerServidor(connScanner)` |
| 10 | **Bônus** — Autenticação com usuário e senha (lista hardcoded) | ✅ | `servidor.go:34-38` — `map[string]string` com alice, bob, carol |
| 11 | **Bônus** — TLS com certificado autoassinado gerado em memória | ✅ | `servidor.go:105-143` — `gerarCertificado()` com `crypto/tls` + `crypto/x509` |
| 12 | Código funciona em rede real (não só localhost) | ✅ | `servidor.go:340` — escuta em `0.0.0.0:8080`; cliente aceita host via argumento |
| 13 | Apenas os arquivos `servidor.go` e `cliente.go` como entregáveis | ✅ | Estrutura do projeto confirmada — nenhuma dependência externa |

**Resultado: 13/13 itens atendidos — incluindo os dois bônus.**
