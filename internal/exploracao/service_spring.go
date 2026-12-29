package exploracao

import (
	"regexp"
	"strings"
)

// No Spring a rota é a soma do @RequestMapping da classe com o @GetMapping do
// método, em linhas diferentes. Este leitor percorre o arquivo Java ou Kotlin
// inteiro, sem confundir comentário e texto com código.

type mapeamento struct {
	nome, args string
}

type escopoClasse struct {
	profundidade int
	prefixos     []string
}

var (
	reMapeamento = regexp.MustCompile(`^(Get|Post|Put|Patch|Delete|Request)Mapping$`)
	reConstante  = regexp.MustCompile(`(?:\bString\s+|\bconst\s+val\s+)(\w+)(?:\s*:\s*String)?\s*=\s*"([^"\\\n]*)"`)
	reAtributo   = regexp.MustCompile(`^\s*(\w+)\s*=([^=][\s\S]*)$`)
	reMetodoGET  = regexp.MustCompile(`\b(GET|HEAD)\b`)
	reTipo       = regexp.MustCompile(`^\s+[A-Za-z_]`)
)

// rotasSpring devolve as rotas GET das anotações do Spring e o código sem
// essas anotações, para o leitor por linha não ver os pedaços soltos. Uma
// rota com parte desconhecida (constante de outro arquivo, "${...}") fica de
// fora: sem o prefixo ela seria outra rota.
func rotasSpring(codigo string) ([]Rota, string) {
	constantes := map[string]string{}
	for _, m := range reConstante.FindAllStringSubmatch(codigo, -1) {
		constantes[m[1]] = m[2]
	}
	resto := []byte(codigo)
	var rotas []Rota
	var pendentes []mapeamento
	var classes []escopoClasse
	var novaClasse *escopoClasse
	chaves, parenteses := 0, 0

	doMetodo := func() {
		prefixos := []string{""}
		if len(classes) > 0 {
			prefixos = classes[len(classes)-1].prefixos
		}
		for _, m := range pendentes {
			caminhos, leitura := lerMapeamento(m, constantes)
			if !leitura {
				continue
			}
			for _, p := range prefixos {
				for _, c := range caminhos {
					if r, ok := AnalisarModelo(juntarCaminhos(p, c)); ok {
						r.Origem = OrigemCodigo
						rotas = append(rotas, r)
					}
				}
			}
		}
		pendentes = nil
	}

	for i := 0; i < len(codigo); {
		if fim := pularTexto(codigo, i); fim > i {
			i = fim
			continue
		}
		c := codigo[i]
		switch {
		case c == '@':
			fim := i + 1
			for fim < len(codigo) && (letra(codigo[fim]) || codigo[fim] == '.') {
				fim++
			}
			nome := codigo[i+1 : fim]
			if nome == "interface" {
				i = fim
				continue
			}
			nome = nome[strings.LastIndexByte(nome, '.')+1:]
			args := ""
			abre := fim
			for abre < len(codigo) && strings.IndexByte(" \t\r\n", codigo[abre]) >= 0 {
				abre++
			}
			if abre < len(codigo) && codigo[abre] == '(' {
				fim = fecharParenteses(codigo, abre)
				args = strings.TrimSuffix(codigo[abre+1:fim], ")")
			}
			if reMapeamento.MatchString(nome) {
				if parenteses == 0 {
					pendentes = append(pendentes, mapeamento{nome, args})
				}
				for j := i; j < fim; j++ {
					if resto[j] != '\n' {
						resto[j] = ' '
					}
				}
			}
			i = fim
			continue
		case letra(c):
			fim := i
			for fim < len(codigo) && letra(codigo[fim]) {
				fim++
			}
			palavra := codigo[i:fim]
			declara := palavra == "class" || palavra == "interface" || palavra == "record" || palavra == "enum" || palavra == "object"
			if declara && parenteses == 0 && (i == 0 || codigo[i-1] != '.') && reTipo.MatchString(codigo[fim:]) {
				novaClasse = &escopoClasse{prefixos: prefixosDaClasse(pendentes, constantes)}
				pendentes = nil
			}
			i = fim
			continue
		case c == '(':
			if parenteses == 0 && novaClasse == nil {
				doMetodo()
			}
			parenteses++
		case c == ')':
			if parenteses > 0 {
				parenteses--
			}
		case c == '{':
			chaves++
			if novaClasse != nil && parenteses == 0 {
				novaClasse.profundidade = chaves
				classes = append(classes, *novaClasse)
				novaClasse = nil
			}
		case c == '}':
			if n := len(classes); n > 0 && classes[n-1].profundidade == chaves {
				classes = classes[:n-1]
			}
			if chaves > 0 {
				chaves--
			}
			pendentes = nil
		case c == ';' && parenteses == 0:
			pendentes, novaClasse = nil, nil
		}
		i++
	}
	return rotas, string(resto)
}

func letra(c byte) bool {
	return c == '_' || c == '$' || (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// pularTexto devolve o fim do comentário ou do texto que começa em i, ou i.
func pularTexto(s string, i int) int {
	ate := func(inicio int, marca string) int {
		if j := strings.Index(s[inicio:], marca); j >= 0 {
			return inicio + j + len(marca)
		}
		return len(s)
	}
	switch {
	case strings.HasPrefix(s[i:], "//"):
		return ate(i, "\n")
	case strings.HasPrefix(s[i:], "/*"):
		return ate(i+2, "*/")
	case strings.HasPrefix(s[i:], `"""`):
		return ate(i+3, `"""`)
	case s[i] == '"' || s[i] == '\'':
		for j := i + 1; j < len(s); j++ {
			switch s[j] {
			case '\\':
				j++
			case s[i]:
				return j + 1
			case '\n':
				return j
			}
		}
		return len(s)
	}
	return i
}

// fecharParenteses devolve a posição depois do ")" que fecha o "(" em i.
func fecharParenteses(s string, i int) int {
	nivel := 0
	for i < len(s) {
		if fim := pularTexto(s, i); fim > i {
			i = fim
			continue
		}
		switch s[i] {
		case '(':
			nivel++
		case ')':
			if nivel--; nivel == 0 {
				return i + 1
			}
		}
		i++
	}
	return len(s)
}

// separar quebra s no separador, fora de textos, comentários e agrupamentos.
func separar(s string, sep byte) []string {
	var partes []string
	inicio, nivel := 0, 0
	for i := 0; i < len(s); {
		if fim := pularTexto(s, i); fim > i {
			i = fim
			continue
		}
		switch s[i] {
		case '(', '{', '[':
			nivel++
		case ')', '}', ']':
			nivel--
		case sep:
			if nivel == 0 {
				partes = append(partes, s[inicio:i])
				inicio = i + 1
			}
		}
		i++
	}
	if strings.TrimSpace(s[inicio:]) != "" {
		partes = append(partes, s[inicio:])
	}
	return partes
}

// lerMapeamento devolve os caminhos da anotação e se ela atende GET.
func lerMapeamento(m mapeamento, constantes map[string]string) (caminhos []string, leitura bool) {
	leitura = m.nome == "GetMapping" || m.nome == "RequestMapping"
	declarou := false
	for _, arg := range separar(m.args, ',') {
		nome, valor := "value", arg
		if a := reAtributo.FindStringSubmatch(arg); a != nil {
			nome, valor = a[1], a[2]
		}
		switch nome {
		case "method":
			leitura = leitura && reMetodoGET.MatchString(valor)
		case "value", "path":
			declarou = true
			valor = strings.TrimSpace(valor)
			itens := []string{valor}
			if n := len(valor); n > 1 && (valor[0] == '{' || valor[0] == '[') {
				itens = separar(valor[1:n-1], ',')
			}
			for _, item := range itens {
				if c, ok := textoConstante(item, constantes); ok {
					caminhos = append(caminhos, c)
				}
			}
		}
	}
	if !declarou {
		caminhos = []string{""}
	}
	return caminhos, leitura
}

// textoConstante resolve "a" + CONSTANTE + "b" com o que o arquivo mostra.
func textoConstante(expr string, constantes map[string]string) (string, bool) {
	var b strings.Builder
	for _, p := range separar(expr, '+') {
		p = strings.TrimSpace(p)
		if n := len(p); n >= 2 && p[0] == '"' && p[n-1] == '"' {
			// `\\d` dentro de {id:\\d+}: o escape do Java não faz parte da rota.
			b.WriteString(strings.ReplaceAll(p[1:n-1], `\\`, `\`))
			continue
		}
		v, ok := constantes[p[strings.LastIndexByte(p, '.')+1:]]
		if !ok {
			return "", false
		}
		b.WriteString(v)
	}
	return b.String(), !strings.Contains(b.String(), "${")
}

// prefixosDaClasse devolve os prefixos do @RequestMapping da classe; vazio
// quando há um que não dá para resolver.
func prefixosDaClasse(ms []mapeamento, constantes map[string]string) []string {
	for _, m := range ms {
		if m.nome == "RequestMapping" {
			prefixos, _ := lerMapeamento(m, constantes)
			return prefixos
		}
	}
	return []string{""}
}

func juntarCaminhos(prefixo, caminho string) string {
	if prefixo != "" && !strings.HasPrefix(prefixo, "/") {
		prefixo = "/" + prefixo
	}
	if caminho == "" && prefixo != "" {
		return prefixo
	}
	return strings.TrimRight(prefixo, "/") + "/" + strings.TrimPrefix(caminho, "/")
}
