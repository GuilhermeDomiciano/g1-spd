package main

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"os"
	"strings"
)

// ── Constantes do protocolo (espelho do servidor) ────────────────────────────
const (
	MSG_AUTH_OK   = "AUTH_OK"
	MSG_AUTH_FAIL = "AUTH_FAIL"
	MSG_END       = "END"
	PREFIX_ITEM   = "ITEM:"
	PREFIX_BID    = "BID:"
	PREFIX_WIN    = "WIN:"
	PREFIX_ERROR  = "ERR:"
)

// ── Goroutine de leitura do servidor ─────────────────────────────────────────

// lerServidor fica escutando mensagens do servidor e imprime no terminal
// Roda em goroutine separada para não bloquear a leitura do teclado
func lerServidor(scanner *bufio.Scanner) {
	for scanner.Scan() {
		msg := scanner.Text()

		switch {
		case strings.HasPrefix(msg, PREFIX_ITEM):
			// Novo leilão iniciado: ITEM:nome:lance_inicial
			partes := strings.SplitN(strings.TrimPrefix(msg, PREFIX_ITEM), ":", 2)
			if len(partes) == 2 {
				fmt.Printf("\n[LEILÃO] Item: %s | Lance inicial: R$ %s\n> ", partes[0], partes[1])
			}

		case strings.HasPrefix(msg, PREFIX_BID):
			// Novo lance: BID:autor:valor
			partes := strings.SplitN(strings.TrimPrefix(msg, PREFIX_BID), ":", 2)
			if len(partes) == 2 {
				fmt.Printf("\n[LANCE]  %s → R$ %s\n> ", partes[0], partes[1])
			}

		case strings.HasPrefix(msg, PREFIX_WIN):
			// Leilão encerrado com vencedor: WIN:nome:valor
			partes := strings.SplitN(strings.TrimPrefix(msg, PREFIX_WIN), ":", 2)
			if len(partes) == 2 {
				fmt.Printf("\n[FIM] Vencedor: %s com R$ %s\n", partes[0], partes[1])
			}

		case msg == MSG_END:
			// Leilão encerrado sem lances
			fmt.Println("\n[FIM] Leilão encerrado sem vencedor")

		case strings.HasPrefix(msg, PREFIX_ERROR):
			// Erro enviado pelo servidor
			fmt.Printf("\n[ERRO] %s\n> ", strings.TrimPrefix(msg, PREFIX_ERROR))

		default:
			fmt.Printf("\n[INFO] %s\n> ", msg)
		}
	}

	// Scanner encerrou: servidor fechou a conexão
	fmt.Println("\n[CLIENTE] Conexão com o servidor encerrada")
	os.Exit(0)
}

// ── Main ─────────────────────────────────────────────────────────────────────

func main() {
	if len(os.Args) < 3 {
		fmt.Println("Uso: go run cliente.go <host> <porta>")
		fmt.Println("Exemplo: go run cliente.go localhost 8080")
		os.Exit(1)
	}

	host := os.Args[1]
	porta := os.Args[2]
	endereco := fmt.Sprintf("%s:%s", host, porta)

	// InsecureSkipVerify: aceita o certificado autoassinado do servidor
	// (em produção usaria um CA confiável)
	tlsConfig := &tls.Config{InsecureSkipVerify: true}

	conn, err := tls.Dial("tcp", endereco, tlsConfig)
	if err != nil {
		fmt.Println("[ERRO] Não foi possível conectar:", err)
		os.Exit(1)
	}
	defer conn.Close()

	fmt.Printf("[CLIENTE] Conectado em %s (TLS)\n", endereco)

	// Scanner único para a conexão — compartilhado com lerServidor via goroutine
	connScanner := bufio.NewScanner(conn)

	// Scanner para o teclado (stdin)
	stdinScanner := bufio.NewScanner(os.Stdin)

	// ── Passo 1: autenticação ─────────────────────────────────────────────
	fmt.Print("Nome de usuário: ")
	stdinScanner.Scan()
	nome := strings.TrimSpace(stdinScanner.Text())

	fmt.Print("Senha: ")
	stdinScanner.Scan()
	senha := strings.TrimSpace(stdinScanner.Text())

	// Envia credenciais no formato AUTH:nome:senha
	fmt.Fprintf(conn, "AUTH:%s:%s\n", nome, senha)

	// Aguarda resposta de autenticação
	if !connScanner.Scan() {
		fmt.Println("[ERRO] Sem resposta do servidor")
		os.Exit(1)
	}
	resposta := connScanner.Text()

	switch resposta {
	case MSG_AUTH_FAIL:
		fmt.Println("[ERRO] Autenticação falhou — verifique nome e senha")
		os.Exit(1)
	case MSG_AUTH_OK:
		fmt.Printf("[CLIENTE] Bem-vindo, %s! Autenticado com sucesso.\n", nome)
	default:
		fmt.Println("[ERRO] Resposta inesperada do servidor:", resposta)
		os.Exit(1)
	}

	fmt.Println("Aguardando o servidor iniciar um leilão...")
	fmt.Println("Quando o leilão começar, digite o valor do lance e pressione Enter.")

	// ── Passo 2: inicia goroutine de leitura do servidor ─────────────────
	// A goroutine cuida das notificações em tempo real (lances, encerramento)
	// enquanto o main lê os lances do teclado — as duas não se bloqueiam
	go lerServidor(connScanner)

	// ── Passo 3: loop principal — ler lances do teclado e enviar ─────────
	for {
		fmt.Print("> ")
		if !stdinScanner.Scan() {
			break
		}
		valor := strings.TrimSpace(stdinScanner.Text())
		if valor == "" {
			continue
		}
		// Envia lance no formato BID:valor
		fmt.Fprintf(conn, "BID:%s\n", valor)
	}
}
