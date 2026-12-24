<p align="center"><img src="assets/icon.svg" width="160" alt="Polvo segurando dois MacBooks fechados"></p>

# tentacles

Transforma Macs emprestados em extensões do seu. Você manda jobs por SSH, e cada Mac só trabalha com a tampa fechada e na tomada. Se alguém abre a tampa ou tira o carregador, o daemon mata todos os processos do usuário dos jobs e devolve o sono ao macOS.

## Modos

| Modo | Quando | O que acontece |
| --- | --- | --- |
| trabalhando | tampa fechada, na tomada | jobs liberados |
| parado | tampa aberta ou sem carregador | tudo do usuário dos jobs morre |
| manutenção | `tentacles off`, por até 1 hora | nada morre |

Na tomada, o sono fica desligado mesmo com a tampa aberta. Sem isso, o Mac dormiria ao fechar. Sem carregador, o sono volta ao normal em qualquer modo.

**Cuidado:** em "parado", morre também a sessão de tela do usuário dos jobs, com o trabalho não salvo. Rode `tentacles off` antes de logar nele.

## O que é poupado

- a conexão SSH e o comando `tentacles`;
- um comando que chegou por SSH há menos de 3 segundos;
- programas pequenos do macOS, em `/System`, `/Library/Apple`, `/usr/libexec` e `/usr/sbin`.

## Instalar no seu Mac

Precisa de Apple Silicon e do `gh` logado, porque o repositório é privado (`brew install gh && gh auth login`).

```bash
gh api repos/GabiHert/tentacles/contents/install.sh -H "Accept: application/vnd.github.raw" | sh -s -- sala voce@mac-da-sala.local
```

Isso baixa a última release, confere o checksum, instala em `~/.local/bin`, cadastra o Mac com o apelido `sala` e instala o skill do Claude Code em `~/.claude/skills/tentacles`. O primeiro Mac cadastrado vira o padrão. Outros entram com `tentacles add <apelido> <usuario@mac.local>`.

Para atualizar, rode o mesmo comando. Depois, `tentacles deploy` leva a versão nova para o Mac emprestado.

## Preparar um Mac emprestado

Só com a autorização de quem é dono dele.

1. Criar um usuário admin para os jobs e nunca usar a conta do dono.
2. Ligar o Login Remoto só para esse usuário, com chave e sem senha. Conferir com `ssh voce@mac.local`.
3. Criar no Utilitário de Disco um volume APFS chamado `Jobs`, com cota. Ele limita o disco que os jobs podem usar.
4. Instalar Homebrew e OrbStack, pôr os dados do OrbStack em `/Volumes/Jobs` e definir o limite de memória dele.
5. Do seu Mac, com a tampa dele fechada: `tentacles add <apelido> voce@mac.local` e `tentacles -m <apelido> deploy`.

`deploy` pede a senha do usuário dos jobs e também serve para atualizar. No fim, o daemon fica em manutenção por 1 hora; volte com `tentacles -m <apelido> on`. Para remover, no próprio Mac: `sudo tentacles uninstall`. O registro fica em `/var/log/tentacles.log`.

Com FileVault, alguém precisa destravar o Mac com a senha a cada reinício.

## Usar

```bash
cd meu-projeto
tentacles macs
tentacles run --image node:22 -- sh -c "npm ci && npm test"
tentacles logs -f
tentacles pull dist
tentacles -m sala jobs
```

A cópia deixa de fora `.git`, `.env*`, `node_modules` e o que está no `.gitignore`. Cada Mac roda um job por vez. Um job morto pela tampa ainda não recomeça sozinho.

`tentacles claude "pergunta"` roda o Claude Code no Mac emprestado e devolve JSON. Ele precisa, lá, do Claude Code instalado pelo Homebrew e de um token criado com `claude setup-token` e guardado em `~/.config/tentacles/claude-token`, com permissão 600.

## Usar pelo Claude

O skill, instalado pelo `add`, basta para o Claude Code. Para o Claude Desktop e outros apps, há um servidor MCP no mesmo binário. No Claude Desktop, abra Settings > Developer > Edit Config, acrescente isto, com o caminho completo, e reinicie o app:

```json
{
  "mcpServers": {
    "tentacles": { "command": "/Users/voce/.local/bin/tentacles", "args": ["mcp"] }
  }
}
```

O MCP lista os Macs, roda, acompanha e cancela jobs, traz resultados e faz perguntas ao Claude Code de lá. De propósito, ele não tem `on`, `off`, `deploy`, `add` nem `clean`: esses ficam com você.

## Desenvolver

Precisa de Go e das ferramentas de linha de comando da Apple.

```bash
go test -race ./...
go build -o tentacles .
./tentacles daemon --user "$USER" --dry-run --socket /tmp/tentacles.sock --state /tmp/tentacles-state.json
```

Para publicar uma versão, com a `main` já enviada: `scripts/release.sh v0.2.0`.

`--dry-run` lê os sensores de verdade, mas só registra o que faria.

| Pasta | O que tem |
| --- | --- |
| `internal/policy` | as regras dos modos, sem efeito colateral |
| `internal/daemon`, `sensors`, `procs` | a vigilância, a leitura do Mac e o corte |
| `internal/ctl` | o socket entre o comando e o daemon |
| `internal/macs` | a lista de Macs e apelidos |
| `internal/remote` | jobs, cópia e Claude Code por SSH |
| `internal/mcpserver` | as ferramentas MCP |
| `internal/install` | o LaunchDaemon |
| `skill` | o skill, embutido no binário |
