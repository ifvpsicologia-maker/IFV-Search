# Retomar e reiniciar uma busca interrompida

## Objetivo

Quem parou uma busca, para aliviar o computador ou o navegador, pode continuar essa mesma busca ou refazê-la do zero. A lista já encontrada permanece quando a pessoa escolhe continuar. O mesmo vale para uma busca que falhou.

O programa não reabre o Google Maps no ponto da rolagem. Ele percorre a lista de novo e não grava de novo uma empresa que já está no arquivo da busca.

## O que a pessoa vê

Na busca com status **Interrompida** ou **Falhou**, no lugar de **Parar**, aparecem dois botões:

- **Retomar** volta a procurar e acrescenta só empresas novas na mesma busca.
- **Reiniciar** apaga as empresas dessa busca e faz a mesma pesquisa de novo.

O primeiro clique em **Reiniciar** troca o botão para **Reiniciar?**. O segundo clique executa. Depois de 3 segundos sem o segundo clique, o botão volta a **Reiniciar**, no mesmo padrão de **Excluir**.

Uma busca **Concluída**, **Na fila** ou **Buscando** não mostra esses botões. **Na fila** e **Buscando** continuam com **Parar**.

Nome, palavras, lugar, raio, quantidade, idioma, e-mail e limite de tempo permanecem os da busca original. A data em que ela foi criada também permanece.

## API

Duas rotas, no mesmo padrão de `POST /api/v1/jobs/{id}/stop`:

- `POST /api/v1/jobs/{id}/resume`
- `POST /api/v1/jobs/{id}/restart`

As duas exigem a sessão já usada pelo restante do programa. Sem sessão, a resposta é 401.

As duas aceitam somente status `stopped` ou `failed`. Em `pending`, `working` ou `ok`, respondem 409 com a mensagem `a busca não está parada`. ID inválido responde 422. Busca inexistente responde 404.

Sucesso responde 204 e muda o status para `pending`. As configurações gravadas em `Job.Data` não mudam.

`resume` não apaga nem trunca o CSV `{id}.csv`.

`restart` apaga esse CSV antes de marcar `pending`. Se o arquivo não existe, segue em frente. Se apagar falha, o status não muda e a resposta é 500.

Nenhuma das duas apaga marcas globais (`place_marks`). Elas não pertencem a uma busca.

## Como a busca roda de novo

O executor que já pega uma busca `pending` por vez continua igual. **Retomar** ou **Reiniciar** só devolve a busca para a fila. Se outra estiver **Buscando**, esta fica **Na fila**.

Ao abrir o arquivo de resultado:

- Se o CSV não existe ou tem tamanho zero, a busca cria o arquivo com cabeçalho e grava do zero. É o caso de **Reiniciar** e de uma busca interrompida que ainda não tinha nenhuma empresa.
- Se o CSV já tem conteúdo, a busca abre em modo acréscimo, sem segundo cabeçalho. As identidades já gravadas entram no deduplicador antes de procurar. Uma empresa nova só é escrita quando o deduplicador ainda não a viu.

Usar `runner/resume`: `LoadResultIdentities` para ler o CSV existente, `IdentitySet` como deduplicador e `NewCSVAppendWriter` para escrever. Não criar outro critério de identidade. A identidade já é place id, cid, data id ou link do Maps, o que existir.

`os.Create` no arquivo existente apaga o resultado parcial. O caminho de retomada não pode usá-lo.

Se a pessoa parar de novo no meio, o status volta a `stopped`, o CSV parcial fica no disco e **Retomar** pode ser usado outra vez.

Quando a busca termina sem erro, o status fica `ok`, mesmo que nenhuma empresa nova tenha aparecido. As empresas antigas continuam na lista.

## Erros

Se a abertura do navegador falhar, o status da busca fica `failed`, não `working`. A pessoa vê **Falhou** e pode usar **Retomar** ou **Reiniciar**. Hoje uma falha nesse ponto deixa a busca em **Buscando**.

## Fora deste trabalho

Não há retomada da posição de rolagem do Google. Não há botão desses numa busca concluída. Não muda a regra de uma busca por vez. Não muda marca, planilha, filtro nem a senha.

## Testes

- `resume` numa busca `stopped` com CSV preenchido responde 204, deixa o arquivo intacto e grava `pending`.
- `resume` numa busca `ok` responde 409 e não muda o status.
- `restart` numa busca `stopped` apaga o CSV e grava `pending`.
- `restart` numa busca `working` responde 409 e não apaga o CSV.
- Uma execução retomada, com o navegador substituído por um gravador de teste, mantém a linha antiga e acrescenta só a empresa nova.
- Uma falha ao abrir o navegador grava `failed`.

Na tela, uma busca interrompida mostra **Retomar** e **Reiniciar**. **Reiniciar** só dispara no segundo clique.

## Entrega

O mesmo programa vai para o site `search.ifvhub.com` e para o ZIP `IFV-Search-windows.zip` no GitHub Release `v1.2.0`. As quatro buscas de hospital já interrompidas no site podem ser retomadas por esses botões. Elas não têm empresas salvas, então retomar equivale a começar aquela pesquisa de novo, sem a pessoa digitar outra vez.
