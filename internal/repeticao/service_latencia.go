package repeticao

import (
	"context"
	"math"
	"net/http"
	"sort"

	"github.com/leonardolermen/parallax/pkg/veredito"
)

// Percentil aplica nearest-rank sem modificar as amostras.
func Percentil(amostras []float64, p float64) float64 {
	if len(amostras) == 0 {
		return 0
	}
	s := append([]float64(nil), amostras...)
	sort.Float64s(s)
	i := int(math.Ceil(p/100*float64(len(s)))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(s) {
		i = len(s) - 1
	}
	return s[i]
}

// Regressao informa se o p95 viola o limite relativo ou absoluto.
// A regra relativa vale primeiro: piora da candidata é sempre "branch".
// "pre_existente" fica só quando a única violação é o teto e a base já passava dele.
func Regressao(base, candidata float64, c Config) (bool, veredito.Origem) {
	if candidata > base*(1+c.PercentualLatencia/100) && candidata-base >= c.MinimoLatenciaMs {
		return true, veredito.Branch
	}
	if c.LimiteAbsolutoMs > 0 && candidata > c.LimiteAbsolutoMs {
		if base > c.LimiteAbsolutoMs {
			return true, veredito.PreExistente
		}
		return true, veredito.Branch
	}
	return false, veredito.Branch
}
func percentis(s []float64) veredito.Percentis {
	return veredito.Percentis{P50: Percentil(s, 50), P95: Percentil(s, 95)}
}
func latencias(b, c []float64) veredito.Latencias {
	pb, pc := percentis(b), percentis(c)
	return veredito.Latencias{Base: pb, Candidata: pc, Delta: veredito.Percentis{P50: pc.P50 - pb.P50, P95: pc.P95 - pb.P95}}
}

// aquecimentoLatencia é quantas chamadas por lado são descartadas antes de
// medir: as primeiras pegam JIT, conexão nova e cache vazio.
const aquecimentoLatencia = 5

type grupoLatencia struct {
	base, candidata []float64
	pares           []par
}

func suspeito(p95 float64, c Config) bool {
	return p95 >= c.MinimoLatenciaMs || (c.LimiteAbsolutoMs > 0 && p95 > c.LimiteAbsolutoMs)
}

// medirLatencias julga a latência de cada endpoint. A candidata só pode violar
// a regra se o p95 dela chega ao mínimo ou passa do teto; só esses endpoints
// são medidos de novo, com aquecimento e amostras suficientes.
func medirLatencias(ctx context.Context, c Config, grupos map[string]*grupoLatencia) ([]veredito.Achado, []string, error) {
	var achados []veredito.Achado
	var inconclusivos []string
	eps := make([]string, 0, len(grupos))
	for ep, g := range grupos {
		// Com 5xx o tempo é o da falha (retries, timeout interno), que já tem
		// o próprio achado.
		if temFalha(g.pares) {
			continue
		}
		if suspeito(Percentil(g.candidata, 95), c) {
			eps = append(eps, ep)
		}
	}
	sort.Strings(eps)
	client := novoCliente(c)
	defer client.CloseIdleConnections()
	// Um endpoint por vez: medições simultâneas disputam a mesma máquina.
	for _, ep := range eps {
		g := grupos[ep]
		base, candidata := g.base, g.candidata
		if metodoSeguro(g.pares[0].troca.Metodo) {
			base, candidata = remedir(ctx, client, c, g.pares)
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
		}
		if len(base) < c.AmostrasLatencia {
			// Método inseguro que nem na primeira passada violou a regra não é
			// suspeita; o resto ficou sem confirmação.
			if ok, _ := Regressao(Percentil(g.base, 95), Percentil(g.candidata, 95), c); ok || metodoSeguro(g.pares[0].troca.Metodo) {
				inconclusivos = append(inconclusivos, ep)
			}
			continue
		}
		l := latencias(base, candidata)
		if ok, o := Regressao(l.Base.P95, l.Candidata.P95, c); ok {
			b, a := g.pares[0].base.Lado, g.pares[0].candidata.Lado
			b.LatenciaMs, a.LatenciaMs = l.Base.P95, l.Candidata.P95
			achados = append(achados, veredito.Achado{Tipo: veredito.Latencia, Origem: o, Endpoint: ep, Reproducao: curl(g.pares[0].troca, c), Base: b, Candidata: a})
		}
	}
	return achados, inconclusivos, nil
}

// remedir chama os dois lados em sequência, passando por todas as trocas do
// endpoint. Para na primeira resposta que não serve de amostra (erro, corpo
// incompleto ou status diferente do da primeira passada): insistir contra um
// 429 ou um timeout só atrapalha o serviço.
func remedir(ctx context.Context, client *http.Client, c Config, pares []par) (base, candidata []float64) {
	for i := 0; i < aquecimentoLatencia+c.AmostrasLatencia; i++ {
		p := pares[i%len(pares)]
		var b, a resposta
		if i%2 == 0 {
			b = enviar(ctx, client, c, c.Base, p.troca)
			a = enviar(ctx, client, c, c.Candidata, p.troca)
		} else {
			a = enviar(ctx, client, c, c.Candidata, p.troca)
			b = enviar(ctx, client, c, c.Base, p.troca)
		}
		if ctx.Err() != nil || b.Incompleta || a.Incompleta || b.Status != p.base.Status || a.Status != p.candidata.Status {
			return base, candidata
		}
		if i >= aquecimentoLatencia {
			base = append(base, b.LatenciaMs)
			candidata = append(candidata, a.LatenciaMs)
		}
	}
	return base, candidata
}

func temFalha(pares []par) bool {
	for _, p := range pares {
		if falha(p.base) || falha(p.candidata) {
			return true
		}
	}
	return false
}
