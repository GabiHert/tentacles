<p align="center"><img src="assets/icon.svg" width="160" alt="Polvo segurando dois MacBooks fechados"></p>

# tentacles

Transforma Macs emprestados em extensões do seu. Você manda jobs por SSH, e cada Mac só trabalha com a tampa fechada e na tomada. Se alguém abre a tampa ou tira o carregador, o daemon mata todos os processos do usuário dos jobs e devolve o sono ao macOS.

## Começar

São dois Macs com Apple Silicon na mesma rede: o **seu**, de onde saem os jobs, e o **emprestado**, onde eles rodam.

### 1. No Mac emprestado, com a autorização do dono

1. Em Ajustes do Sistema > Usuários e Grupos, crie um usuário **administrador** só para os jobs. Não use a conta do dono: o tentacles mata tudo o que esse usuário estiver rodando.
2. Em Ajustes do Sistema > Geral > Compartilhamento, ligue o **Login Remoto** e permita o acesso desse usuário.
3. Anote o endereço que aparece ali, como `mac-da-sala.local`.
4. Deixe o Mac na tomada, com a tampa aberta.

### 2. No seu Mac

Instale o comando:

```bash
curl -fsSL https://raw.githubusercontent.com/GabiHert/tentacles/main/install.sh | sh
```

Abra outra janela do Terminal e prepare o Mac emprestado. `sala` é o apelido que você vai usar para ele, e `jobs` é o usuário criado no passo 1:

```bash
tentacles setup sala jobs@mac-da-sala.local
```

Na primeira vez, o SSH pede para confirmar o endereço (`yes`) e a senha do usuário. Depois, o `sudo` pede a mesma senha. O resto é automático:

- cria uma chave SSH, se você não tiver, e desliga o login por senha **só para o usuário dos jobs**;
- cria o volume `Jobs`, com limite de 20 GB;
- instala o OrbStack, depois de conferir a assinatura, com limite de 4 GB de memória;
- instala o daemon, em manutenção por 1 hora;
- roda um container de teste, cadastra o Mac e instala o skill do Claude Code.

Para outros limites: `tentacles setup --disk 40 --memory 8 sala jobs@mac-da-sala.local`. Se algo falhar no meio, corrija e rode o mesmo comando de novo.

### 3. Começar a trabalhar

Feche a tampa do Mac emprestado, na tomada, e rode no seu:

```bash
tentacles -m sala on
```

Quando aparecer `modo: trabalhando`, ele está pronto.

### Bom saber

- **FileVault:** depois de reiniciar, o Mac emprestado para na tela de senha, e nada roda até alguém destravá-lo com uma senha.
- **Segredos:** o volume `Jobs` não é protegido pelo FileVault.
- **OrbStack:** é grátis só para uso pessoal. Veja a [licença](https://docs.orbstack.dev/licensing).
- **Atualizar:** rode o instalador de novo e depois `tentacles -m sala deploy`.
- **Remover:** no Mac emprestado, `sudo tentacles uninstall` tira o daemon. O OrbStack, o volume e a regra em `/etc/ssh/sshd_config.d/050-tentacles.conf` ficam, para você apagar se quiser.
- **Registro:** `/var/log/tentacles.log`, no Mac emprestado.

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

`tentacles claude "pergunta"` roda o Claude Code no Mac emprestado e devolve JSON. Antes, rode uma vez `tentacles claude-login`: ele instala o Claude Code lá e guarda um token da sua conta.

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

## Usar pelo Claude

O skill, instalado pelo `setup`, basta para o Claude Code. Para o Claude Desktop e outros apps, há um servidor MCP no mesmo binário. No Claude Desktop, abra Settings > Developer > Edit Config, acrescente isto, com o caminho completo, e reinicie o app:

```json
{
  "mcpServers": {
    "tentacles": { "command": "/Users/voce/.local/bin/tentacles", "args": ["mcp"] }
  }
}
```

O MCP lista os Macs, roda, acompanha e cancela jobs, traz resultados e faz perguntas ao Claude Code de lá. De propósito, ele não tem `on`, `off`, `setup`, `deploy`, `add` nem `clean`: esses ficam com você.

## Desenvolver

Precisa de Go e das ferramentas de linha de comando da Apple.

```bash
go test -race ./...
go build -o tentacles .
./tentacles daemon --user "$USER" --dry-run --socket /tmp/tentacles.sock --state /tmp/tentacles-state.json
```

`TENTACLES_SLOW=1 go test ./internal/prepare` testa também a criação do volume, em um disco virtual, e o download do OrbStack.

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
| `internal/prepare` | a preparação de um Mac novo |
| `internal/install` | o LaunchDaemon |
| `skill` | o skill, embutido no binário |
