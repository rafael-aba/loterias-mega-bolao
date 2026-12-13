# Bolões da família

Site (em português) e backend em Go para organizar os bolões da família. O site hospeda vários bolões;
só admins criam e editam (nome, números por pessoa, valor, PIX, início e término opcional, no horário de Brasília).
No término, o bolão encerra e monta os jogos sozinho.

Cada bolão tem suas páginas:

- **Instruções** e **Apostar:** a pessoa informa o nome completo e escolhe os números. Status: *Pendente*.
- **Apostadores:** lista de participantes, números e status. Quem está *Negado* fica oculto, com filtro para mostrar.
  Admins aprovam (*Aguardando Pagamento*), negam (*Negado*) ou confirmam o pagamento (*Completo*).
- **Resumo do Bolão:** total arrecadado, quantas vezes cada número foi escolhido e os jogos que serão feitos.
  O admin pode **sortear** (encerrar) na mão, o que nega quem não pagou. Mudanças de status depois disso recalculam os jogos.

**Minhas Apostas** (de todos os bolões) mostra o QR Code PIX de cada aposta aprovada.

## Regras dos jogos

- Total = valor por pessoa × participantes com status *Completo*.
- Preço oficial da Mega-Sena: um jogo de *n* números custa C(n,6) × R$6 (7 números = R$42, 8 = R$168, 9 = R$504, 10 = R$1.260…, até 20).
- São feitos os maiores jogos possíveis primeiro, até o dinheiro acabar. O que sobrar abaixo de R$6 aparece como saldo.
- Cada escolha vale uma vaga: um número escolhido por *k* pessoas aparece em no máximo *k* jogos.
  Cada jogo pega os números com mais vagas restantes (empate: menor número primeiro). Sem números suficientes, aparece um “?”.

## Rodando

```sh
cd backend
go test ./...
CONFIG_PATH=config.example.yaml go run . -memory   # sem MongoDB, para testar
```

Em produção a imagem `ghcr.io/rafael-aba/loterias-mega-bolao-backend` é publicada pelo GitHub Actions a cada push na `main`.
Veja `backend/config.example.yaml` e `docker-compose.example.yml`.
