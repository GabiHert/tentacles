# tentacles

Leia o README.md antes de mudar algo. Textos para o usuário em português; código e comentários em inglês.

- O daemon protege quem emprestou o Mac. Ele não pode depender de `internal/remote`, do OrbStack nem da rede.
- Nada no código pode supor um Mac, usuário ou endereço específico.
- Mudança de regra começa em `internal/policy`, com teste.
- `internal/prepare` roda como root no Mac de outra pessoa: cada passo precisa poder repetir sem estragar o que já existe.
- Rode `go vet ./... && go test -race ./...` antes de terminar.
- Teste o daemon com `--dry-run`. Sem isso, ele mata a sessão do usuário dos jobs, inclusive o Claude Code.
- O MCP não oferece `on`, `off`, `setup`, `deploy`, `add` nem `clean`: só uma pessoa roda esses.
- Comando novo ou mudado: atualize também `skill/SKILL.md` e o texto de uso em `main.go`.
