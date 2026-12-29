package repeticao

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/leonardolermen/parallax/internal/platform"
	"github.com/leonardolermen/parallax/pkg/veredito"
)

// Estatisticas resume a repetição. Incompletas conta as trocas comparadas sem a
// resposta inteira de um dos lados (corpo acima de --max-body ou leitura
// interrompida) e sem falha na candidata.
type Estatisticas struct {
	Total       int                `json:"total"`
	Identicas   int                `json:"identicas"`
	Diferentes  int                `json:"diferentes"`
	Puladas     int                `json:"puladas"`
	Incompletas int                `json:"incompletas"`
	Latencia    veredito.Latencias `json:"latencia"`
	// LatenciaInconclusiva são os endpoints com suspeita de latência que não
	// deu para medir de novo; não viram achado.
	LatenciaInconclusiva []string `json:"latencia_inconclusiva,omitempty"`
}
type Resultado struct {
	ID           string            `json:"id"`
	Estatisticas Estatisticas      `json:"estatisticas"`
	Achados      []veredito.Achado `json:"achados"`
}

func (r Resultado) MarshalJSON() ([]byte, error) {
	type plain Resultado
	p := plain(r)
	if p.Achados == nil {
		p.Achados = []veredito.Achado{}
	}
	return json.Marshal(p)
}

// Repetir valida toda a entrada antes de enviar qualquer requisicao.
func Repetir(ctx context.Context, c Config, r io.Reader) (Resultado, error) {
	out := Resultado{Achados: []veredito.Achado{}}
	if err := c.Validar(); err != nil {
		return out, err
	}
	ts, err := carregar(ctx, r)
	if err != nil {
		return out, err
	}
	ps, err := executar(ctx, c, ts)
	if err != nil {
		return out, fmt.Errorf("motor: repetir: %w", err)
	}
	out.ID = platform.NovoID()
	grupos := map[string]*grupoLatencia{}
	var bs, cs []float64
	for _, p := range ps {
		if p.pulada {
			out.Estatisticas.Puladas++
			continue
		}
		out.Estatisticas.Total++
		achados := comparar(p.troca, c, p.base, p.candidata)
		if len(achados) == 0 {
			out.Estatisticas.Identicas++
		} else {
			out.Estatisticas.Diferentes++
		}
		out.Achados = append(out.Achados, achados...)
		if !falha(p.candidata) && (p.base.Incompleta || p.candidata.Incompleta) {
			out.Estatisticas.Incompletas++
		}
		if p.base.Incompleta || p.candidata.Incompleta || p.base.Erro != "" || p.candidata.Erro != "" {
			continue
		}
		bs = append(bs, p.base.LatenciaMs)
		cs = append(cs, p.candidata.LatenciaMs)
		ep := Endpoint(p.troca.Metodo, p.troca.Caminho)
		g := grupos[ep]
		if g == nil {
			g = &grupoLatencia{}
			grupos[ep] = g
		}
		g.pares = append(g.pares, p)
		g.base = append(g.base, p.base.LatenciaMs)
		g.candidata = append(g.candidata, p.candidata.LatenciaMs)
	}
	out.Estatisticas.Latencia = latencias(bs, cs)
	achados, inconclusivos, err := medirLatencias(ctx, c, grupos)
	if err != nil {
		return out, fmt.Errorf("motor: medir latência: %w", err)
	}
	out.Achados = append(out.Achados, achados...)
	out.Estatisticas.LatenciaInconclusiva = inconclusivos
	return out, nil
}
