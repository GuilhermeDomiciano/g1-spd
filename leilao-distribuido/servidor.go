package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ── Constantes do protocolo ──────────────────────────────────────────────────
const (
	MSG_AUTH_OK   = "AUTH_OK"
	MSG_AUTH_FAIL = "AUTH_FAIL"
	MSG_END       = "END"
	PREFIX_ITEM   = "ITEM:"
	PREFIX_BID    = "BID:"
	PREFIX_WIN    = "WIN:"
	PREFIX_ERROR  = "ERR:"
)

// ── Usuários autorizados (hardcoded) ─────────────────────────────────────────
var usuarios = map[string]string{
	"alice": "1234",
	"bob":   "5678",
	"carol": "9012",
}

// ── Estruturas de dados ──────────────────────────────────────────────────────

// Lance registrado no histórico do leilão
type Lance struct {
	autor     string
	valor     float64
	timestamp time.Time
}

// Leilao mantém todo o estado compartilhado entre goroutines
type Leilao struct {
	mu         sync.Mutex          // protege todos os campos abaixo (race condition)
	item       string
	lanceAtual float64
	vencedor   string
	ativo      bool
	inicio     time.Time
	historico  []Lance
	clientes   map[net.Conn]string // conn → nome do cliente autenticado
}

// Estado global do leilão (único leilão por vez)
var leilao = &Leilao{
	clientes: make(map[net.Conn]string),
}

// ── Funções auxiliares ───────────────────────────────────────────────────────

// broadcast envia a mensagem para todos os clientes conectados
// ATENÇÃO: deve ser chamado com leilao.mu já travado
func broadcast(msg string) {
	for conn := range leilao.clientes {
		fmt.Fprintf(conn, "%s\n", msg)
	}
}

// salvarHistorico grava o log do leilão em arquivo .txt ao encerrar
func salvarHistorico() {
	timestamp := time.Now().Format("20060102_150405")
	nomeArquivo := fmt.Sprintf("historico_leilao_%s.txt", timestamp)

	f, err := os.Create(nomeArquivo)
	if err != nil {
		fmt.Println("[ERRO] Não foi possível salvar o histórico:", err)
		return
	}
	defer f.Close()

	fmt.Fprintf(f, "=== LEILÃO: %s ===\n", leilao.item)
	fmt.Fprintf(f, "Início: %s\n", leilao.inicio.Format("2006-01-02 15:04:05"))
	for _, l := range leilao.historico {
		fmt.Fprintf(f, "[%s] %s deu lance de R$ %.2f\n",
			l.timestamp.Format("15:04:05"), l.autor, l.valor)
	}
	fmt.Fprintf(f, "Encerrado: %s\n", time.Now().Format("2006-01-02 15:04:05"))
	if leilao.vencedor != "" {
		fmt.Fprintf(f, "VENCEDOR: %s — R$ %.2f\n", leilao.vencedor, leilao.lanceAtual)
	} else {
		fmt.Fprintf(f, "Encerrado sem lances.\n")
	}

	fmt.Printf("[SERVIDOR] Histórico salvo em %s\n", nomeArquivo)
}

// gerarCertificado gera um certificado TLS autoassinado na inicialização
func gerarCertificado() tls.Certificate {
	// Gera par de chaves ECDSA P-256
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}

	// Template do certificado: válido por 24h, aceita localhost e 127.0.0.1
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{Organization: []string{"Leilao Distribuido"}},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}

	// Cria o certificado autoassinado (template assina a si mesmo)
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &chave.PublicKey, chave)
	if err != nil {
		panic(err)
	}

	chaveBytes, err := x509.MarshalECPrivateKey(chave)
	if err != nil {
		panic(err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	chavePEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: chaveBytes})

	cert, err := tls.X509KeyPair(certPEM, chavePEM)
	if err != nil {
		panic(err)
	}
	return cert
}

// ── Goroutine de tratamento de cliente ──────────────────────────────────────

// handleClient roda em goroutine separada para cada cliente conectado
func handleClient(conn net.Conn) {
	// Remove o cliente da lista e fecha a conexão ao sair
	defer func() {
		leilao.mu.Lock()
		nome := leilao.clientes[conn]
		delete(leilao.clientes, conn)
		leilao.mu.Unlock()
		conn.Close()
		fmt.Printf("[SERVIDOR] %s desconectou\n", nome)
	}()

	scanner := bufio.NewScanner(conn)

	// ── Passo 1: autenticação ──────────────────────────────────────────────
	if !scanner.Scan() {
		return
	}
	linha := scanner.Text()

	// Espera mensagem no formato AUTH:nome:senha
	if !strings.HasPrefix(linha, "AUTH:") {
		fmt.Fprintf(conn, "%s\n", MSG_AUTH_FAIL)
		return
	}
	partes := strings.SplitN(linha, ":", 3)
	if len(partes) != 3 {
		fmt.Fprintf(conn, "%s\n", MSG_AUTH_FAIL)
		return
	}
	nome, senha := partes[1], partes[2]

	// Valida credenciais contra o mapa hardcoded
	senhaCorreta, existe := usuarios[nome]
	if !existe || senhaCorreta != senha {
		fmt.Fprintf(conn, "%s\n", MSG_AUTH_FAIL)
		return
	}
	fmt.Fprintf(conn, "%s\n", MSG_AUTH_OK)

	// ── Registra cliente e envia estado atual se houver leilão ativo ──────
	leilao.mu.Lock()
	leilao.clientes[conn] = nome
	if leilao.ativo {
		// Informa o novo participante sobre o leilão em andamento
		fmt.Fprintf(conn, "%s%s:%.2f\n", PREFIX_ITEM, leilao.item, leilao.lanceAtual)
	}
	leilao.mu.Unlock()

	fmt.Printf("[SERVIDOR] %s conectou e autenticou\n", nome)

	// ── Passo 2: loop de recebimento de lances ────────────────────────────
	for scanner.Scan() {
		linha := scanner.Text()

		if !strings.HasPrefix(linha, "BID:") {
			continue // ignora mensagens desconhecidas
		}

		valorStr := strings.TrimPrefix(linha, "BID:")
		valor, err := strconv.ParseFloat(valorStr, 64)
		if err != nil {
			fmt.Fprintf(conn, "%sValor inválido\n", PREFIX_ERROR)
			continue
		}

		leilao.mu.Lock()

		if !leilao.ativo {
			fmt.Fprintf(conn, "%sNenhum leilão ativo no momento\n", PREFIX_ERROR)
			leilao.mu.Unlock()
			continue
		}

		// Valida: novo lance deve ser maior que o atual
		if valor <= leilao.lanceAtual {
			fmt.Fprintf(conn, "%sLance deve ser maior que R$ %.2f\n", PREFIX_ERROR, leilao.lanceAtual)
			leilao.mu.Unlock()
			continue
		}

		// Registra o lance válido
		leilao.lanceAtual = valor
		leilao.vencedor = nome
		leilao.historico = append(leilao.historico, Lance{
			autor:     nome,
			valor:     valor,
			timestamp: time.Now(),
		})

		// Notifica TODOS os clientes conectados (broadcast)
		msg := fmt.Sprintf("%s%s:%.2f", PREFIX_BID, nome, valor)
		broadcast(msg)
		fmt.Printf("[LEILÃO] %s deu lance de R$ %.2f\n", nome, valor)

		leilao.mu.Unlock()
	}
}

// ── Goroutine do operador (stdin) ────────────────────────────────────────────

// operadorLoop lê comandos do operador no terminal e controla o leilão
func operadorLoop() {
	scanner := bufio.NewScanner(os.Stdin)
	fmt.Println("Comandos disponíveis:")
	fmt.Println("  start <item> <lance_inicial>  — inicia um novo leilão")
	fmt.Println("  end                           — encerra o leilão atual")
	fmt.Print("> ")

	for scanner.Scan() {
		linha := scanner.Text()
		campos := strings.Fields(linha)
		if len(campos) == 0 {
			fmt.Print("> ")
			continue
		}

		switch campos[0] {

		case "start":
			// start <nome do item> <lance inicial>
			if len(campos) < 3 {
				fmt.Println("[ERRO] Uso: start <item> <lance_inicial>")
				fmt.Print("> ")
				continue
			}
			nomeItem := strings.Join(campos[1:len(campos)-1], " ")
			lanceInicial, err := strconv.ParseFloat(campos[len(campos)-1], 64)
			if err != nil {
				fmt.Println("[ERRO] Lance inicial inválido")
				fmt.Print("> ")
				continue
			}

			leilao.mu.Lock()
			if leilao.ativo {
				fmt.Println("[ERRO] Já existe um leilão ativo. Encerre com 'end' primeiro.")
				leilao.mu.Unlock()
				fmt.Print("> ")
				continue
			}
			leilao.item = nomeItem
			leilao.lanceAtual = lanceInicial
			leilao.vencedor = ""
			leilao.ativo = true
			leilao.inicio = time.Now()
			leilao.historico = nil

			// Notifica todos os clientes sobre o novo leilão
			broadcast(fmt.Sprintf("%s%s:%.2f", PREFIX_ITEM, nomeItem, lanceInicial))
			fmt.Printf("[LEILÃO] Iniciado: %s — Lance inicial: R$ %.2f\n", nomeItem, lanceInicial)
			leilao.mu.Unlock()

		case "end":
			leilao.mu.Lock()
			if !leilao.ativo {
				fmt.Println("[ERRO] Nenhum leilão ativo")
				leilao.mu.Unlock()
				fmt.Print("> ")
				continue
			}
			leilao.ativo = false

			// Define mensagem de encerramento com ou sem vencedor
			var msg string
			if leilao.vencedor == "" {
				msg = MSG_END
				fmt.Println("[LEILÃO] Encerrado sem lances")
			} else {
				msg = fmt.Sprintf("%s%s:%.2f", PREFIX_WIN, leilao.vencedor, leilao.lanceAtual)
				fmt.Printf("[LEILÃO] Encerrado — Vencedor: %s com R$ %.2f\n", leilao.vencedor, leilao.lanceAtual)
			}

			broadcast(msg)
			salvarHistorico()
			leilao.mu.Unlock()

		default:
			fmt.Println("[ERRO] Comando desconhecido. Use 'start' ou 'end'")
		}

		fmt.Print("> ")
	}
}

// ── Main ─────────────────────────────────────────────────────────────────────

func main() {
	// Gera certificado TLS autoassinado em memória (sem arquivo em disco)
	cert := gerarCertificado()
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cert}}

	// tls.Listen substitui net.Listen — mesma API, mas com criptografia
	listener, err := tls.Listen("tcp", ":8080", tlsConfig)
	if err != nil {
		fmt.Println("[ERRO] Não foi possível iniciar o servidor:", err)
		os.Exit(1)
	}
	defer listener.Close()

	fmt.Println("[SERVIDOR] Rodando na porta 8080 com TLS")

	// Goroutine separada para ler comandos do operador no terminal
	go operadorLoop()

	// Loop principal: aceita novas conexões e dispara uma goroutine por cliente
	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("[AVISO] Erro ao aceitar conexão:", err)
			continue
		}
		go handleClient(conn) // uma goroutine por cliente
	}
}
