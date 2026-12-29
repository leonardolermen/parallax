package repeticao

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leonardolermen/parallax/internal/captura"
	"github.com/leonardolermen/parallax/pkg/veredito"
)

// servidor responde depois da espera que a função der para a n-ésima chamada.
func servidor(t *testing.T, espera func(n int32) time.Duration, status func(n int32) int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := n.Add(1)
		time.Sleep(espera(i))
		w.WriteHeader(status(i))
	}))
	t.Cleanup(s.Close)
	return s, &n
}

func sempre200(int32) int        { return 200 }
func rapido(int32) time.Duration { return 0 }
func lento(int32) time.Duration  { return 60 * time.Millisecond }
func frio(n int32) time.Duration {
	if n <= 3 {
		return 80 * time.Millisecond
	}
	return 0
}

func repetirEm(t *testing.T, base, candidata string, mut func(*Config), ts ...captura.Troca) Resultado {
	t.Helper()
	c := ConfigPadrao()
	c.Base, c.Candidata = base, candidata
	if mut != nil {
		mut(&c)
	}
	r, err := Repetir(context.Background(), c, capturaTeste(ts...))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCandidataFriaNaoEhRegressao(t *testing.T) {
	b, _ := servidor(t, rapido, sempre200)
	a, _ := servidor(t, frio, sempre200)
	r := repetirEm(t, b.URL, a.URL, nil, captura.Troca{Metodo: "GET", Caminho: "/x"})
	if len(r.Achados) != 0 || len(r.Estatisticas.LatenciaInconclusiva) != 0 {
		t.Fatalf("%+v", r)
	}
}

// A base fria na primeira passada não pode esconder uma candidata lenta.
func TestBaseFriaNaoEscondeRegressao(t *testing.T) {
	b, _ := servidor(t, frio, sempre200)
	a, _ := servidor(t, lento, sempre200)
	r := repetirEm(t, b.URL, a.URL, nil, captura.Troca{Metodo: "GET", Caminho: "/x"})
	if len(r.Achados) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestEndpointRapidoNaoRecebeEnvioExtra(t *testing.T) {
	b, nb := servidor(t, rapido, sempre200)
	a, na := servidor(t, rapido, sempre200)
	repetirEm(t, b.URL, a.URL, func(c *Config) { c.MinimoLatenciaMs = 5000 }, captura.Troca{Metodo: "GET", Caminho: "/x"})
	if nb.Load() != 1 || na.Load() != 1 {
		t.Fatalf("chamadas: base %d, candidata %d", nb.Load(), na.Load())
	}
}

func TestMetodoInseguroNuncaEhRemedido(t *testing.T) {
	b, nb := servidor(t, rapido, sempre200)
	a, na := servidor(t, lento, sempre200)
	r := repetirEm(t, b.URL, a.URL, func(c *Config) { c.PermitirInseguros = true }, captura.Troca{Metodo: "POST", Caminho: "/pedidos"})
	if nb.Load() != 1 || na.Load() != 1 {
		t.Fatalf("POST repetido: base %d, candidata %d", nb.Load(), na.Load())
	}
	if len(r.Achados) != 0 || !reflect.DeepEqual(r.Estatisticas.LatenciaInconclusiva, []string{"POST /pedidos"}) {
		t.Fatalf("%+v", r)
	}
}

func TestRemedicaoParaNoLimiteDeRequisicoes(t *testing.T) {
	b, _ := servidor(t, rapido, sempre200)
	a, na := servidor(t, lento, func(n int32) int {
		if n > 3 {
			return 429
		}
		return 200
	})
	r := repetirEm(t, b.URL, a.URL, nil, captura.Troca{Metodo: "GET", Caminho: "/x"})
	if len(r.Achados) != 0 || !reflect.DeepEqual(r.Estatisticas.LatenciaInconclusiva, []string{"GET /x"}) || na.Load() != 4 {
		t.Fatalf("chamadas=%d %+v", na.Load(), r)
	}
}

func TestAmostrasLatenciaPrecisaSerPositivo(t *testing.T) {
	c := configTeste("http://localhost")
	c.AmostrasLatencia = 0
	if c.Validar() == nil {
		t.Fatal("aceitou zero amostras")
	}
}

func TestEndpointComFalhaNaoEhRemedido(t *testing.T) {
	b, nb := servidor(t, lento, func(int32) int { return 502 })
	a, na := servidor(t, lento, func(int32) int { return 502 })
	r := repetirEm(t, b.URL, a.URL, nil, captura.Troca{Metodo: "GET", Caminho: "/x"})
	if nb.Load() != 1 || na.Load() != 1 || len(r.Achados) != 1 || r.Achados[0].Tipo != veredito.ErroNovo {
		t.Fatalf("base=%d candidata=%d %+v", nb.Load(), na.Load(), r)
	}
}
