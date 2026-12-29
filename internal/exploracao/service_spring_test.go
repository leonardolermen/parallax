package exploracao

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRotasSpring(t *testing.T) {
	casos := []struct {
		nome, codigo string
		esperado     []string
	}{
		{"prefixo da classe com o caminho do método", `
@RestController
@RequestMapping("/loja/v1/conta")
public class UsersController {
  /** @GetMapping("/javadoc") não é rota */
  // @GetMapping("/comentario")
  String url = "http://x/@GetMapping(\"/texto\")";
  @GetMapping("/users")
  @Permission(Role.VIEW)
  public List<User> list(@RequestParam(name = "q") String q) { return List.of(); }
  @GetMapping
  public Account get() { return null; }
  @GetMapping("/{id:[0-9a-f]+}")
  public Account one(@PathVariable String id) { if (id == null) { return null; } return null; }
  @PostMapping("/users") public void criar() {}
}`, []string{"/loja/v1/conta/users", "/loja/v1/conta", "/loja/v1/conta/{id}"}},
		{"classe sem prefixo", `class A { @GetMapping("/loja/v1/info") Object t() { return null; } }`,
			[]string{"/loja/v1/info"}},
		{"várias linhas, listas e barras", `
@RequestMapping(
    path = {"/a/", "b"},
    produces = "application/json")
class A {
  @GetMapping(
      value = {"x", "/y"},
      produces = "text/plain")
  Object x() { return null; }
}`, []string{"/a/x", "/a/y", "/b/x", "/b/y"}},
		{"RequestMapping no método", `
@RequestMapping("/p")
class A {
  @RequestMapping(value = "/ler", method = RequestMethod.GET) Object a() { return null; }
  @RequestMapping(value = "/gravar", method = RequestMethod.POST) Object b() { return null; }
  @RequestMapping(value = "/dois", method = {RequestMethod.POST, RequestMethod.GET}) Object c() { return null; }
}`, []string{"/p/ler", "/p/dois"}},
		{"constantes do mesmo arquivo; de fora não são adivinhadas", `
@RequestMapping(A.BASE + "/v1")
class A {
  static final String BASE = "/api";
  @GetMapping(BASE) Object a() { return null; }
  @GetMapping(Outra.X) Object b() { return null; }
  @GetMapping("${app.rota}") Object c() { return null; }
}`, []string{"/api/v1/api"}},
		{"prefixo desconhecido não vira rota sem prefixo", `
@RequestMapping(Rotas.BASE) class A { @GetMapping("/users") Object a() { return null; } }`, nil},
		{"duas classes e classe interna", `
@RequestMapping("/um") class A {
  record Corpo(String nome) {}
  static class Interna { void f() { Class<?> c = A.class; } }
  @GetMapping("/a") Object a() { return null; }
}
class B { @GetMapping("/b") Object b() { return null; } }`, []string{"/um/a", "/b"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			rotas, _ := rotasSpring(c.codigo)
			if got := modelos(rotas); !reflect.DeepEqual(got, c.esperado) {
				t.Fatalf("rotas = %v; esperado %v", got, c.esperado)
			}
		})
	}
}

func TestRotasSpringKotlin(t *testing.T) {
	rotas, _ := rotasSpring(`
@RequestMapping("/k")
class K(private val s: Servico) {
  @GetMapping("/{id}")
  fun um(@PathVariable id: String) = s.um(id)
  @GetMapping(value = ["/a", "/b"])
  fun ab(): Any { return "" }
}`)
	if got := modelos(rotas); !reflect.DeepEqual(got, []string{"/k/{id}", "/k/a", "/k/b"}) {
		t.Fatalf("rotas = %v", got)
	}
}

// Java sem fechamento ou com texto solto não pode travar nem estourar.
func TestRotasSpringCodigoQuebrado(t *testing.T) {
	for _, s := range []string{"@", "@GetMapping(", `@GetMapping("/a`, "class A {", "}}}@GetMapping", `"""`, "/*", "'"} {
		rotasSpring(s)
	}
}

func TestLerRotasDoCodigoSpring(t *testing.T) {
	dir := t.TempDir()
	codigo := "@RequestMapping(\"/api\")\nclass A {\n  @GetMapping(\"/users\")\n  Object a() { return null; }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "A.java"), []byte(codigo), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := LerRotasDoCodigo([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if got := modelos(rs); !reflect.DeepEqual(got, []string{"/api/users"}) {
		t.Fatalf("rotas = %v; nem /api nem /users sozinhos são rotas", got)
	}
}
