---
name: tentacles
description: Roda jobs pesados (testes, builds, treinos, containers) em outros Macs da rede de casa, com o comando tentacles. Use quando o usuário pedir para rodar algo em outro Mac, em um Mac emprestado, em um tentáculo, pelo apelido de um Mac cadastrado ou fora deste Mac; para ver ou cancelar esses jobs; ou para pedir ao Claude Code de outro Mac uma verificação ou limpeza.
---

# Macs emprestados

Cada Mac cadastrado é de outra pessoa. Ele só trabalha com a tampa fechada e na tomada. Se alguém abre a tampa ou tira o carregador, tudo morre na hora, e isso é o esperado.

`tentacles macs` lista os apelidos, o modo de cada um e o padrão. Todo comando abaixo vai para o padrão; para outro Mac, ponha `-m <apelido>` logo depois de `tentacles`.

## Rodar um job

1. `tentacles macs`. Escolha um Mac em `trabalhando`. Em `parado`, peça ao usuário para fechar a tampa e ligar o carregador. Em `manutenção`, o job roda, mas avise que a vigilância está pausada.
2. Na pasta do projeto: `tentacles run --image node:22 -- sh -c "npm ci && npm test"`. O comando imprime o nome do job e volta na hora.
3. `tentacles jobs` mostra o estado. `tentacles logs <job>` mostra a saída. `tentacles logs -f <job>` espera até o fim, então rode em segundo plano.
4. `tentacles pull <caminho>` traz um resultado, como `tentacles pull dist`. Ele sobrescreve o arquivo local de mesmo nome.

O que saber:

- A pasta vira `/app` no container. Ficam de fora `.git`, `.env*`, `node_modules` e o que está no `.gitignore`.
- Cada Mac roda um job por vez. Memória e disco são limitados pelo dono e podem ser poucos.
- Um job morto não recomeça sozinho. `Exited (0)` em `tentacles jobs` é sucesso. Outro código é falha ou corte; `tentacles status` ajuda a distinguir.
- `sem resposta` quer dizer que o Mac está dormindo, fora da rede, esperando a senha depois de reiniciar ou sem o tentacles instalado. Avise o usuário em vez de insistir.

## Claude Code do outro Mac

`tentacles claude "pergunta"` roda `claude -p` lá, na pasta do usuário, e devolve JSON. A resposta está em `result`, e `is_error` diz se falhou.

- Sem opções, o que precisaria de aprovação é negado. Bom para verificar: `tentacles claude "o que ocupa mais espaço em ~/Library/Caches? Não apague nada."`
- Para mudar algo, libere só o necessário, como `--allowedTools "Bash(brew cleanup:*)"`. Mostre antes ao usuário o que vai mudar e espere o sim.
- Nunca use `--dangerously-skip-permissions`: o Mac é de outra pessoa.

## Preparar um Mac novo

`tentacles setup <apelido> <usuario@mac.local>` faz tudo, mas pede senhas. Não rode você: dê o comando ao usuário, para ele rodar no Terminal. Antes, no Mac novo, ele precisa criar um usuário administrador só para os jobs e ligar o Login Remoto.

## Só com o pedido do usuário

- `tentacles on`: com a tampa aberta, fecha a sessão dele lá, com o que não estiver salvo.
- `tentacles off`: pausa a proteção do dono do Mac por 1 hora.
- `tentacles cancel`, `clean`, `setup`, `claude-login`, `deploy`, `add`, `use` e `remove`.

Antes de mandar um projeto que pareça ser da empresa do usuário, pergunte se pode. Não mande segredos: o disco dos jobs pode não ser protegido por senha.
