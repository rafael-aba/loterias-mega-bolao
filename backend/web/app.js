"use strict";

const STATUS = {
  pendente: "Pendente",
  aguardando_pagamento: "Aguardando Pagamento",
  negado: "Negado",
  completo: "Completo",
};

let estado = { admin: "" };
let bolao = null; // bolão que está sendo visto
let soAguardando = false; // filtro de admins: só quem está "Aguardando Pagamento"
// Quem o admin acabou de marcar como pago continua na lista filtrada, para dar tempo de avisar no WhatsApp.
const recemAlterados = new Set();
let menuBolao = null; // último bolão visto, mostrado no menu das páginas gerais
const urlB = (sub = "") => `#/b/${encodeURIComponent(bolao.id)}${sub}`;
const apiB = (sub = "") => `/api/boloes/${encodeURIComponent(bolao.id)}${sub}`;
const FASES = { aberto: "Aberto", em_breve: "Em breve", encerrado: "Encerrado" };
const faseBadge = (f) => `<span class="status fase-${f}">${FASES[f] || f}</span>`;
const FUSO = "America/Sao_Paulo";
const conteudo = document.getElementById("conteudo");

const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const bolasDe = (nums) => (nums || []).map((n) => `<span class="bola">${String(n).padStart(2, "0")}</span>`).join(" ");
const reais = (c) => (c / 100).toLocaleString("pt-BR", { style: "currency", currency: "BRL" });
// Formata o WhatsApp enquanto a pessoa digita: 11912345678 -> (11) 91234-5678.
// Quem começa com "+" (número de outro país) digita do jeito que quiser.
function mascaraTel(v) {
  if (v.trim().startsWith("+")) return v;
  let d = v.replace(/\D/g, "");
  if (d.length > 11 && d.startsWith("55")) d = d.slice(2);
  d = d.slice(0, 11);
  if (d.length <= 2) return d.length ? `(${d}` : "";
  const ddd = d.slice(0, 2), resto = d.slice(2);
  const corte = resto.length > 8 ? 5 : 4;
  return resto.length > corte ? `(${ddd}) ${resto.slice(0, corte)}-${resto.slice(corte)}` : `(${ddd}) ${resto}`;
}

// Mostra um WhatsApp guardado só com dígitos (5511912345678) como +55 (11) 91234-5678.
function fmtTel(t) {
  const m = String(t || "").match(/^55(\d{2})(\d{4,5})(\d{4})$/);
  return m ? `(${m[1]}) ${m[2]}-${m[3]}` : (t ? `+${t}` : "");
}
const badge = (s) => `<span class="status st-${s}">${STATUS[s] || s}</span>`;
// Partes de uma data no horário de Brasília: { ano, mes, dia, hora, min } (24 horas).
function partesSP(d) {
  const p = Object.fromEntries(new Intl.DateTimeFormat("en-CA", {
    timeZone: FUSO, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  }).formatToParts(new Date(d)).map((x) => [x.type, x.value]));
  return { ano: p.year, mes: p.month, dia: p.day, hora: p.hour, min: p.minute };
}
const dataISO = (d) => { const p = partesSP(d); return `${p.ano}-${p.mes}-${p.dia}`; };
const dataHora = (d) => `${dataISO(d)} ${partesSP(d).hora}:${partesSP(d).min}`;
const dataLonga = (d) => `${dataISO(d)} às ${partesSP(d).hora}:${partesSP(d).min}`;

// Campo de data (AAAA-MM-DD) e hora (24 horas), no horário de Brasília.
function campoDataHora(id, rotulo, iso, obrigatorio) {
  const p = iso ? partesSP(iso) : null;
  const opcoes = (n, atual) => Array.from({ length: n }, (_, i) => String(i).padStart(2, "0"))
    .map((x) => `<option${x === atual ? " selected" : ""}>${x}</option>`).join("");
  return `<label for="${id}-d">${rotulo}</label>
    <div class="data-hora">
      <input id="${id}-d" type="text" inputmode="numeric" placeholder="AAAA-MM-DD" maxlength="10"
        pattern="\\d{4}-\\d{2}-\\d{2}" title="Use o formato AAAA-MM-DD" ${obrigatorio ? "required" : ""} value="${p ? `${p.ano}-${p.mes}-${p.dia}` : ""}">
      <button type="button" class="sec cal" data-cal="${id}" title="Escolher no calendário" aria-label="Escolher no calendário">📅</button>
      <input type="date" class="cal-oculto" id="${id}-cal" tabindex="-1" aria-hidden="true">
      <select id="${id}-h" aria-label="Hora">${opcoes(24, p ? p.hora : "00")}</select>
      <span>:</span>
      <select id="${id}-m" aria-label="Minuto">${opcoes(60, p ? p.min : "00")}</select>
    </div>`;
}
function ligarCalendarios(raiz) {
  raiz.querySelectorAll("[data-cal]").forEach((bt) => {
    const id = bt.dataset.cal, texto = document.getElementById(`${id}-d`), cal = document.getElementById(`${id}-cal`);
    bt.onclick = () => {
      if (/^\d{4}-\d{2}-\d{2}$/.test(texto.value)) cal.value = texto.value;
      try { cal.showPicker(); } catch (_) { cal.click(); }
    };
    cal.onchange = () => { if (cal.value) texto.value = cal.value; };
  });
}
// Lê o campo e devolve a data em RFC 3339 (horário de Brasília, UTC-3, sem horário de verão desde 2019).
function lerDataHora(id) {
  const d = document.getElementById(`${id}-d`).value.trim();
  if (!d) return "";
  const m = d.match(/^(\d{4})-(\d{2})-(\d{2})$/);
  const dt = m && new Date(Date.UTC(+m[1], +m[2] - 1, +m[3]));
  if (!dt || dt.getUTCMonth() !== +m[2] - 1 || dt.getUTCDate() !== +m[3]) throw new Error(`Data inválida: “${d}”. Use AAAA-MM-DD.`);
  return `${d}T${document.getElementById(`${id}-h`).value}:${document.getElementById(`${id}-m`).value}:00-03:00`;
}

async function api(metodo, url, corpo) {
  const r = await fetch(url, {
    method: metodo,
    headers: corpo ? { "Content-Type": "application/json" } : {},
    body: corpo ? JSON.stringify(corpo) : undefined,
    credentials: "same-origin",
  });
  if (r.status === 204) return null;
  const dados = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(dados.erro || "Algo deu errado. Tente novamente.");
  return dados;
}

// ---------- minhas apostas (salvas neste aparelho) ----------
const minhas = {
  todas: () => JSON.parse(localStorage.getItem("minhasApostas") || "[]"),
  add(token, nome) {
    const l = this.todas().filter((x) => x.token !== token);
    l.push({ token, nome });
    localStorage.setItem("minhasApostas", JSON.stringify(l));
  },
  remover(token) {
    localStorage.setItem("minhasApostas", JSON.stringify(this.todas().filter((x) => x.token !== token)));
  },
};

// ---------- menu ----------
const menu = document.getElementById("menu");
const fundo = document.getElementById("fundo");
const btnMenu = document.getElementById("menu-btn");
function abrirMenu(abrir) {
  menu.classList.toggle("aberto", abrir);
  menu.setAttribute("aria-hidden", String(!abrir));
  btnMenu.setAttribute("aria-expanded", String(abrir));
  fundo.hidden = !abrir;
}
btnMenu.onclick = () => abrirMenu(!menu.classList.contains("aberto"));
fundo.onclick = () => abrirMenu(false);
menu.addEventListener("click", (e) => { if (e.target.tagName === "A") abrirMenu(false); });

function atualizarMenu(rota) {
  let html = `<a href="#/boloes" data-rota="inicio">Todos os bolões</a>`;
  // Nas páginas gerais (Bolões, Minhas Apostas…) o menu continua mostrando o último bolão visto.
  const mb = bolao || menuBolao;
  if (mb) {
    const u = (sub = "") => `#/b/${encodeURIComponent(mb.id)}${sub}`;
    const r = (nome) => (bolao ? nome : "");
    html += `<hr><div class="menu-titulo">${esc(mb.nome)}</div>
      <a href="${u()}" data-rota="${r("instrucoes")}">Instruções</a>
      <a href="${u("/apostar")}" data-rota="${r("apostar")}">Apostar</a>
      <a href="${u("/apostadores")}" data-rota="${r("apostadores")}">Apostadores</a>
      <a href="${u("/resumo")}" data-rota="${r("resumo")}">Resumo do Bolão</a>
      ${estado.admin ? `<a href="${u("/editar")}" data-rota="${r("editar")}">Editar bolão</a>` : ""}`;
  }
  html += `<hr><a href="#/minha-aposta" data-rota="minha-aposta">Minhas Apostas</a>`;
  if (estado.admin) html += `<a href="#/novo" data-rota="novo">Novo bolão</a>`;
  html += `<hr><a href="#/admin" data-rota="admin">${estado.admin ? `Admin: ${esc(estado.admin)} (sair)` : "Entrar (admin)"}</a>`;
  const links = document.getElementById("menu-links");
  links.innerHTML = html;
  links.querySelectorAll("a").forEach((a) => a.classList.toggle("ativo", a.dataset.rota === rota));
  atualizarAbas(rota, mb);
}

// Barra de abas fixa no rodapé: as quatro páginas que quase todo mundo usa.
function atualizarAbas(rota, mb) {
  const u = (sub = "") => (mb ? `#/b/${encodeURIComponent(mb.id)}${sub}` : "#/boloes");
  const abas = [
    ["instrucoes", u(), "📖", "Instruções"],
    ["apostar", u("/apostar"), "🎯", "Apostar"],
    ["minha-aposta", "#/minha-aposta", "🎟️", "Minhas Apostas"],
    ["resumo", u("/resumo"), "📊", "Resumo do Bolão"],
  ];
  document.getElementById("abas").innerHTML = abas.map(([r, href, icone, nome]) =>
    `<a href="${href}" class="${r === rota ? "ativa" : ""}"${r === rota ? ' aria-current="page"' : ""}>
      <span class="icone" aria-hidden="true">${icone}</span><span class="rotulo">${nome}</span></a>`).join("");
}

// ---------- tema (escuro por padrão) ----------
function aplicarTema() {
  const tema = localStorage.getItem("tema") === "claro" ? "claro" : "escuro";
  document.documentElement.dataset.tema = tema;
  document.getElementById("tema").textContent = tema === "escuro" ? "☀️ Modo claro" : "🌙 Modo escuro";
}
document.getElementById("tema").onclick = () => {
  localStorage.setItem("tema", document.documentElement.dataset.tema === "escuro" ? "claro" : "escuro");
  aplicarTema();
};
aplicarTema();

// ---------- rotas ----------
const NOMES = {
  inicio: "Bolões", instrucoes: "Instruções", apostar: "Apostar", apostadores: "Apostadores", resumo: "Resumo do Bolão",
  editar: "Editar bolão", novo: "Novo bolão", "minha-aposta": "Minhas Apostas",
};

// Bolão usado pelos links antigos (#/apostar etc.): o último visto, ou o primeiro da lista.
async function bolaoPadrao() {
  const lista = await api("GET", "/api/boloes");
  const ultimo = localStorage.getItem("bolaoAtual");
  return (lista.find((b) => b.id === ultimo) || lista[0] || {}).id;
}

function titulo(nome, sub) {
  document.getElementById("pagina").textContent = nome;
  document.getElementById("titulo").textContent = sub;
  document.title = `${nome} · ${sub}`;
}

async function rotear() {
  abrirMenu(false);
  recemAlterados.clear();
  const partes = location.hash.replace(/^#\/?/, "").split("/").map(decodeURIComponent);
  try { estado = await api("GET", "/api/estado"); } catch (_) { /* segue com o estado anterior */ }
  conteudo.innerHTML = `<p class="mini">Carregando…</p>`;
  let rota, pagina, param;
  try {
    if (partes[0] === "b" && partes[1]) {
      bolao = await api("GET", `/api/boloes/${encodeURIComponent(partes[1])}`);
      localStorage.setItem("bolaoAtual", bolao.id);
      menuBolao = bolao;
      const paginas = { instrucoes, apostar: registrar, apostadores, resumo: aposta, editar: editarBolao };
      rota = paginas[partes[2]] ? partes[2] : "instrucoes";
      pagina = paginas[rota];
    } else {
      // A página inicial é a de Instruções do último bolão visto (ou do primeiro da lista).
      const legado = { "": "", instrucoes: "", apostar: "/apostar", registrar: "/apostar", apostadores: "/apostadores", aposta: "/resumo" };
      if (partes[0] in legado) {
        const id = await bolaoPadrao();
        location.replace(id ? `#/b/${encodeURIComponent(id)}${legado[partes[0]]}` : "#/boloes");
        return;
      }
      const paginas = { boloes: inicio, "minha-aposta": minhaAposta, admin, novo: novoBolao };
      const chave = paginas[partes[0]] ? partes[0] : "boloes";
      pagina = paginas[chave];
      rota = chave === "boloes" ? "inicio" : chave;
      param = partes[1];
      bolao = null;
      const ultimo = localStorage.getItem("bolaoAtual");
      if (ultimo && (!menuBolao || menuBolao.id !== ultimo)) {
        try { menuBolao = await api("GET", `/api/boloes/${encodeURIComponent(ultimo)}`); } catch (_) { menuBolao = null; }
      }
      if (!menuBolao) {
        try { menuBolao = (await api("GET", "/api/boloes"))[0] || null; } catch (_) { /* sem bolão nas abas */ }
      }
    }
    atualizarMenu(rota);
    titulo(rota === "admin" ? (estado.admin ? "Sair" : "Entrar (admin)") : NOMES[rota], bolao ? bolao.nome : "Bolões da família");
    await pagina(param, partes[2]);
  } catch (e) {
    atualizarMenu(rota);
    conteudo.innerHTML = `<div class="cartao erro">${esc(e.message)}</div>`;
  }
}
window.addEventListener("hashchange", rotear);
rotear();

// ---------- Bolões (início) ----------
function periodo(b) {
  return b.fim ? `De ${dataHora(b.inicio)} até ${dataHora(b.fim)}` : `A partir de ${dataHora(b.inicio)} (sem data de término)`;
}

async function inicio() {
  const lista = await api("GET", "/api/boloes");
  const cartoes = lista.map((b) => `
    <a class="cartao cartao-link" href="#/b/${encodeURIComponent(b.id)}">
      <div class="linha-titulo"><b>${esc(b.nome)}</b> ${faseBadge(b.fase)}</div>
      <p class="mini">${periodo(b)}</p>
      <p class="mini">${reais(b.contribuicaoCentavos)} por pessoa · ${b.numerosPorPessoa} ${b.numerosPorPessoa === 1 ? "número" : "números"} por aposta</p>
    </a>`).join("");
  conteudo.innerHTML = `
    ${estado.admin ? `<div class="acoes" style="margin:0 0 16px"><a class="btn botao-link" href="#/novo">+ Novo bolão</a></div>` : ""}
    ${cartoes || `<div class="cartao"><p>Nenhum bolão por enquanto.${estado.admin ? " Crie o primeiro em “Novo bolão”." : ""}</p></div>`}`;
}

// ---------- Instruções ----------
async function instrucoes() {
  const qtd = bolao.numerosPorPessoa;
  const valor = reais(bolao.contribuicaoCentavos);
  conteudo.innerHTML = `
    <div class="cartao instrucoes">
      <h3>Bem-vindo ao ${esc(bolao.nome)}! 🍀</h3>
      <p>Vamos juntar a família para apostar na Mega-Sena. Cada participante contribui com <b>${valor}</b>
      e sugere <b>${qtd === 1 ? "1 número" : `${qtd} números diferentes`}</b> de 1 a 60. Com o dinheiro arrecadado, fazemos os maiores jogos possíveis
      usando os números sugeridos por todos.</p>
      <p>${faseBadge(bolao.fase)} <span class="mini">${periodo(bolao)} (horário de Brasília)</span></p>
      ${bolao.fase === "encerrado"
        ? `<div class="aviso">As apostas estão encerradas. Veja os jogos em <a href="${urlB("/resumo")}">Resumo do Bolão</a>.</div>`
        : bolao.fase === "em_breve"
          ? `<div class="aviso">As apostas começam em ${dataLonga(bolao.inicio)}.</div>`
          : `<div class="acoes"><a class="btn botao-link" href="${urlB("/apostar")}">Quero apostar</a></div>`}
    </div>

    <div class="cartao instrucoes">
      <h3>Regras</h3>
      <ul>
        <li><b>Apenas uma aposta por pessoa.</b></li>
        <li><b>Somente maiores de 18 anos</b> podem participar.</li>
        <li>Cada aposta custa <b>${valor}</b> e tem <b>${qtd} números diferentes</b>, de 1 a 60.</li>
        <li><b>Pague somente usando o QR Code (ou o PIX copia e cola) mostrado para a sua aposta.</b>
        Cada código é único e é assim que identificamos o seu pagamento.</li>
        <li>${bolao.fim ? `As apostas encerram em <b>${dataLonga(bolao.fim)}</b>, e os jogos são montados automaticamente nessa hora.` : "Os organizadores avisam quando as apostas forem encerradas."}
        Quem ainda não tiver o pagamento confirmado fica de fora.</li>
      </ul>
    </div>

    <div class="cartao instrucoes">
      <h3>Como funciona</h3>
      <ol class="passos">
        <li><b>Faça sua aposta.</b> Em <a href="${urlB("/apostar")}">Apostar</a>, informe seu nome, seu WhatsApp e escolha seus ${qtd} números.
        Sua aposta fica com o status ${badge("pendente")}.</li>
        <li><b>Aguarde a aprovação.</b> Um organizador confere a aposta. Quando aprovada, o status muda para
        ${badge("aguardando_pagamento")} e você recebe um aviso no WhatsApp. Se não for aprovada, fica como ${badge("negado")}.</li>
        <li><b>Pague com o PIX.</b> Depois de aprovada, a página <a href="#/minha-aposta">Minhas Apostas</a> mostra o QR Code e o código
        copia e cola para pagar ${valor}. Guarde o link dessa página para voltar depois.</li>
        <li><b>Confirmação.</b> Quando o organizador confirmar o pagamento, você recebe outro aviso no WhatsApp e sua aposta fica ${badge("completo")}
        e os seus números entram no conjunto de números do bolão.</li>
      </ol>
    </div>

    <div class="cartao instrucoes">
      <h3>Suas apostas ficam no seu aparelho</h3>
      <ul>
        <li>Cada aposta fica salva no <b>aparelho (celular ou computador) e navegador</b> onde ela foi feita.</li>
        <li>Se você <b>limpar o cache</b> ou os dados do navegador, ou abrir o site em outro aparelho, suas apostas podem não aparecer.
        Elas continuam valendo!</li>
        <li>Se isso acontecer, vá em <a href="#/minha-aposta">Minhas Apostas</a> e use <b>Adicionar uma aposta a este aparelho</b>
        com o link ou o código da aposta. Por isso, <b>guarde o link</b> que aparece na sua aposta.</li>
        <li>Não sabe o link? Fale com um dos organizadores.</li>
      </ul>
    </div>

    <div class="cartao instrucoes">
      <h3>Como os jogos são montados</h3>
      <ul>
        <li>O total arrecadado é usado para fazer os <b>maiores jogos possíveis</b>, pelo preço oficial da Mega-Sena
        (${reais(bolao.apostaSimplesCentavos)} o jogo simples de 6 números; jogos com mais números custam mais).</li>
        <li>Os números de cada jogo vêm dos números sugeridos pelos participantes com status Completo.
        Os mais sugeridos entram primeiro.</li>
        <li>Cada sugestão vale uma vaga: um número sugerido por 3 pessoas pode aparecer em até 3 jogos.</li>
        <li>Se ainda faltarem números para completar um jogo, aparece um <span class="bola q" style="width:28px;height:28px">?</span>.</li>
        <li>Acompanhe tudo em <a href="${urlB("/apostadores")}">Apostadores</a> e <a href="${urlB("/resumo")}">Resumo do Bolão</a>.</li>
      </ul>
    </div>`;
}

// ---------- Apostar ----------
async function registrar() {
  if (bolao.fase === "encerrado") {
    conteudo.innerHTML = `<div class="aviso">As apostas estão encerradas. Confira o resultado em <a href="${urlB("/resumo")}">Resumo do Bolão</a>.</div>`;
    return;
  }
  if (bolao.fase === "em_breve") {
    conteudo.innerHTML = `<div class="aviso">As apostas deste bolão começam em ${dataLonga(bolao.inicio)}.</div>`;
    return;
  }
  formAposta(bolao, {
    intro: `Depois que um admin aprovar, você verá o QR Code do PIX para pagar.`,
    botao: "Confirmar aposta",
    enviar: async (nome, numeros, telefone) => {
      const r = await api("POST", apiB("/apostadores"), { nome, telefone, numeros });
      minhas.add(r.token, nome);
      location.hash = `#/minha-aposta/${r.token}`;
    },
  });
}

// Formulário de nome e números, usado para apostar e para editar uma aposta.
function formAposta(b, { nome = "", telefone = "", numeros = [], intro, botao, enviar, voltar = "" }) {
  const qtd = b.numerosPorPessoa;
  const txtQtd = qtd === 1 ? "1 número" : `${qtd} números diferentes`;
  let escolhidos = numeros.filter((n) => n >= 1 && n <= 60).slice(0, qtd);
  conteudo.innerHTML = `
    <div class="cartao">
      <p>Cada participante escolhe <b>${txtQtd}</b> e contribui com <b>${reais(b.contribuicaoCentavos)}</b>.
      ${intro}</p>
      <form id="form">
        <label for="nome">Seu nome completo</label>
        <input id="nome" class="campo-grande" type="text" maxlength="80" autocomplete="name" placeholder="Nome e sobrenome" required value="${esc(nome)}">
        <label for="telefone">Seu WhatsApp (com DDD)</label>
        <input id="telefone" class="campo-grande" type="tel" inputmode="tel" maxlength="20" autocomplete="tel" placeholder="(11) 91234-5678" required value="${esc(fmtTel(telefone))}">
        <p class="mini">Digite só os números, com o DDD. Exemplo: <b>11 91234 5678</b>.
        Os organizadores usam para avisar quando sua aposta for aprovada e quando o pagamento for confirmado. Só eles veem esse número.</p>
        <label>${qtd === 1 ? "Seu número da sorte" : "Seus números da sorte"} <span class="mini" id="contador"></span></label>
        <div class="acoes" style="margin:0 0 10px"><button type="button" class="btn sec pequeno" id="aleatorio">🎲 ${qtd === 1 ? "Número aleatório" : "Números aleatórios"}</button></div>
        <div class="grade" id="grade"></div>
        <div class="acoes"><button class="btn" id="enviar" disabled>${botao}</button>${voltar}</div>
        <div id="msg"></div>
      </form>
    </div>`;
  const campoTel = document.getElementById("telefone");
  campoTel.oninput = () => { campoTel.value = mascaraTel(campoTel.value); };
  const grade = document.getElementById("grade");
  const atualizar = () => {
    [...grade.children].forEach((el, i) => el.classList.toggle("sel", escolhidos.includes(i + 1)));
    document.getElementById("contador").textContent = `(${escolhidos.length} de ${qtd})`;
    document.getElementById("enviar").disabled = escolhidos.length !== qtd;
  };
  for (let n = 1; n <= 60; n++) {
    const el = document.createElement("button");
    el.type = "button";
    el.className = "num";
    el.textContent = String(n).padStart(2, "0");
    el.onclick = () => {
      if (escolhidos.includes(n)) escolhidos = escolhidos.filter((x) => x !== n);
      else {
        escolhidos.push(n);
        if (escolhidos.length > qtd) escolhidos.shift(); // troca o mais antigo
      }
      atualizar();
    };
    grade.appendChild(el);
  }
  atualizar();
  document.getElementById("aleatorio").onclick = () => {
    const todos = Array.from({ length: 60 }, (_, i) => i + 1);
    escolhidos = [];
    while (escolhidos.length < qtd) {
      const [n] = todos.splice(Math.floor(Math.random() * todos.length), 1);
      escolhidos.push(n);
    }
    atualizar();
  };
  document.getElementById("form").onsubmit = async (e) => {
    e.preventDefault();
    const nomeDigitado = document.getElementById("nome").value.trim();
    const msg = document.getElementById("msg");
    const erro = (t) => { msg.innerHTML = `<p class="erro">${t}</p>`; msg.scrollIntoView({ behavior: "smooth", block: "center" }); };
    if (nomeDigitado.split(/\s+/).filter(Boolean).length < 2) { erro("Informe seu nome completo (nome e sobrenome)."); document.getElementById("nome").focus(); return; }
    const tel = document.getElementById("telefone").value.trim();
    const digitos = tel.replace(/\D/g, "");
    if (digitos.length < 10) { erro("Informe seu WhatsApp com DDD, por exemplo (11) 91234-5678."); campoTel.focus(); return; }
    if (escolhidos.length !== qtd) { erro(`Escolha ${txtQtd}.`); return; }
    try {
      await enviar(nomeDigitado, [...escolhidos].sort((x, y) => x - y), tel);
    } catch (err) {
      erro(esc(err.message));
    }
  };
}

// ---------- Minhas Apostas ----------
const linkDaAposta = (token) => `${location.origin}/#/minha-aposta/${token}`;

async function minhaAposta(token, sub) {
  if (!token) return listaMinhas();
  const d = await api("GET", `/api/minha-aposta/${encodeURIComponent(token)}`);
  const p = d.apostador;
  const b = d.bolao;
  minhas.add(token, p.nome);
  titulo(sub === "editar" ? "Editar aposta" : "Minhas Apostas", b.nome);
  const urlAposta = `#/minha-aposta/${encodeURIComponent(token)}`;
  const editavel = b.fase === "aberto";
  if (sub === "editar") {
    if (!editavel) {
      conteudo.innerHTML = `<div class="aviso">As apostas deste bolão já foram encerradas, então não dá mais para editar. <a href="${urlAposta}">Voltar para a aposta</a>.</div>`;
      return;
    }
    return formAposta(b, {
      nome: p.nome, telefone: p.telefone || "", numeros: p.numeros || [],
      intro: p.status === "completo" || p.status === "aguardando"
        ? `Seu status continua <b>${STATUS[p.status]}</b> depois de salvar; não precisa pagar de novo.`
        : `Você pode editar até as apostas deste bolão encerrarem.`,
      botao: "Salvar alterações",
      voltar: `<a class="btn sec botao-sec" href="${urlAposta}">Cancelar</a>`,
      enviar: async (nome, numeros, telefone) => {
        await api("PUT", `/api/minha-aposta/${encodeURIComponent(token)}`, { nome, telefone, numeros });
        minhas.add(token, nome);
        location.hash = urlAposta;
      },
    });
  }
  const link = linkDaAposta(token);
  let corpo = "";
  if (p.status === "pendente") corpo = `<p>Seu registro está aguardando aprovação de um admin. Volte a esta página mais tarde.</p>`;
  if (p.status === "negado") corpo = `<p>Seu registro não foi aprovado. Fale com um dos organizadores.</p>`;
  if (p.status === "completo") corpo = `<p class="ok"><b>Pagamento confirmado! Você está no bolão. Boa sorte! 🍀</b></p>`;
  if (d.pix) {
    corpo = `
      <p>Aprovado! Pague <b>${reais(d.pix.valorCentavos)}</b> via PIX lendo o QR Code abaixo
      ou usando o “copia e cola”. Depois que um admin confirmar o pagamento, seu status muda para <b>Completo</b>.</p>
      <img class="qr" src="/api/minha-aposta/${encodeURIComponent(token)}/qrcode.png" alt="QR Code PIX">
      <label for="copia">PIX copia e cola</label>
      <textarea id="copia" class="copia" rows="4" readonly>${esc(d.pix.copiaECola)}</textarea>
      <div class="acoes"><button class="btn" id="copiar">Copiar código</button></div>
      <p class="mini">Favorecido: ${esc(d.pix.favorecido)} · Chave PIX: ${esc(d.pix.chave)} · Referência: ${esc(p.referencia)}</p>`;
  }
  conteudo.innerHTML = `
    
    <div class="cartao">
      <p><b>${esc(p.nome)}</b> · ${(p.numeros || []).length === 1 ? "número" : "números"} ${bolasDe(p.numeros)}</p>
      <p>Status: ${badge(p.status)}</p>
      <p class="mini">WhatsApp: ${p.telefone ? esc(fmtTel(p.telefone)) : `não informado${editavel ? ` · <a href="${urlAposta}/editar">adicionar</a>` : ""}`}</p>
      <p class="mini">Bolão: <a href="#/b/${encodeURIComponent(b.id)}">${esc(b.nome)}</a></p>
      ${p.invalido ? `<div class="aviso">Este registro não vale: cada pessoa precisa escolher ${b.numerosPorPessoa} números diferentes.${editavel ? ` <a href="${urlAposta}/editar">Edite sua aposta</a>.` : ""}</div>` : ""}
      ${corpo}
      ${editavel ? `<div class="acoes"><a class="btn sec pequeno botao-sec" href="${urlAposta}/editar">✏️ Editar aposta</a></div>
        <p class="mini">Você pode mudar seu nome e seus números até as apostas encerrarem${b.fim ? ` (${dataLonga(b.fim)})` : ""}.</p>` : ""}
    </div>
    <div class="cartao">
      <b>Link da sua aposta</b>
      <p class="mini">Sua aposta fica salva neste aparelho. Guarde este link (ou o código) para abri-la em outro aparelho
      ou se ela sumir depois de limpar o cache do navegador.</p>
      <p class="mini"><a href="${esc(link)}">${esc(link)}</a><br>Código: <code>${esc(token)}</code></p>
      <div class="acoes"><button class="btn sec pequeno" id="copiar-link">Copiar link</button>
      <a class="btn sec pequeno botao-sec" href="#/minha-aposta">Ver todas as minhas apostas</a></div>
    </div>
    <div class="cartao">
      <b>Remover deste aparelho</b>
      <p class="mini">A aposta continua valendo; só deixa de aparecer em Minhas Apostas neste aparelho.
      Para vê-la de novo, use o link ou o código acima.</p>
      <div class="acoes"><button class="btn sec pequeno perigo-sec" id="remover-aposta">Remover deste aparelho</button></div>
    </div>`;
  document.getElementById("remover-aposta").onclick = () => {
    if (!confirm(`Remover a aposta de ${p.nome} deste aparelho? A aposta continua valendo; só deixa de aparecer aqui.`)) return;
    minhas.remover(token);
    location.hash = "#/minha-aposta";
  };
  const copiarLink = document.getElementById("copiar-link");
  copiarLink.onclick = async () => { await copiarTexto(link); copiarLink.textContent = "Link copiado!"; };
  const copiar = document.getElementById("copiar");
  if (copiar) copiar.onclick = async () => {
    const t = document.getElementById("copia");
    await copiarTexto(t.value);
    copiar.textContent = "Copiado!";
  };
}

async function copiarTexto(texto) {
  try { await navigator.clipboard.writeText(texto); return; } catch (_) { /* usa o método antigo */ }
  const t = document.createElement("textarea");
  t.value = texto; document.body.appendChild(t); t.select(); document.execCommand("copy"); t.remove();
}

async function listaMinhas() {
  const lista = minhas.todas();
  const itens = await Promise.all(lista.map(async (x) => {
    try {
      const d = await api("GET", `/api/minha-aposta/${encodeURIComponent(x.token)}`);
      return { ...x, p: d.apostador, b: d.bolao };
    } catch (e) {
      return { ...x, erro: e.message };
    }
  }));
  const dica = {
    pendente: "Aguardando aprovação",
    aguardando_pagamento: "👉 Toque aqui para pagar com PIX",
    completo: "Pagamento confirmado ✅",
    negado: "Aposta não aprovada",
  };
  const cartoes = itens.map((x) => x.p
    ? `<a class="cartao cartao-link cartao-aposta st-borda-${esc(x.p.status)}" href="#/minha-aposta/${esc(x.token)}">
        <div class="linha-titulo"><span class="nome-aposta">${esc(x.p.nome)}</span><span class="seta" aria-hidden="true">›</span></div>
        <div class="mini">${esc(x.b.nome)}</div>
        <div class="bolas">${bolasDe(x.p.numeros)}</div>
        <div class="rodape-aposta">${badge(x.p.status)}<span class="dica">${dica[x.p.status] || ""}</span></div>
      </a>`
    : `<div class="cartao">
        <p><b>${esc(x.nome)}</b></p><p class="erro">Não foi possível carregar: ${esc(x.erro)}</p>
        <div class="acoes"><button class="btn sec pequeno" data-remover="${esc(x.token)}" data-nome="${esc(x.nome)}">Remover deste aparelho</button></div>
      </div>`).join("");
  conteudo.innerHTML = `
    <div class="aviso">As apostas ficam salvas <b>neste aparelho</b>. Se você limpar o cache do navegador ou usar outro aparelho,
    adicione-as de novo abaixo usando o link ou o código de cada aposta.</div>
    ${cartoes || `<div class="cartao"><p>Nenhuma aposta salva neste aparelho.</p></div>`}
    <div class="cartao">
      <b>Adicionar uma aposta a este aparelho</b>
      <p class="mini">Cole o link da aposta (ou o código de 32 caracteres que aparece nela).</p>
      <form id="form-add">
        <input id="link-add" type="text" placeholder="https://.../#/minha-aposta/... ou código" autocomplete="off">
        <div class="acoes"><button class="btn">Adicionar</button></div>
        <div id="msg"></div>
      </form>
    </div>`;
  conteudo.querySelectorAll("[data-remover]").forEach((b) => b.onclick = () => {
    if (!confirm(`Remover a aposta de ${b.dataset.nome} deste aparelho? A aposta continua valendo; só deixa de aparecer aqui.`)) return;
    minhas.remover(b.dataset.remover);
    listaMinhas();
  });
  document.getElementById("form-add").onsubmit = async (e) => {
    e.preventDefault();
    const msg = document.getElementById("msg");
    const m = document.getElementById("link-add").value.match(/[0-9a-f]{32}/i);
    if (!m) { msg.innerHTML = `<p class="erro">Não encontrei um código de aposta. Cole o link completo ou o código.</p>`; return; }
    const token = m[0].toLowerCase();
    try {
      const d = await api("GET", `/api/minha-aposta/${token}`);
      minhas.add(token, d.apostador.nome);
      listaMinhas();
    } catch (err) {
      msg.innerHTML = `<p class="erro">Aposta não encontrada. Confira o link ou o código.</p>`;
    }
  };
}

// ---------- Apostadores ----------
let mostrarNegados = false;
async function apostadores() {
  const lista = await api("GET", apiB(`/apostadores${mostrarNegados ? "?negados=1" : ""}`));
  const adm = !!estado.admin;
  // Lista compacta que cabe na tela do celular. Admins veem também telefone, referência e as ações embaixo.
  const filtrar = adm && soAguardando;
  const itens = lista.map((p, i) => filtrar && p.status !== "aguardando_pagamento" && !recemAlterados.has(p.id) ? "" : `
    <div class="item-admin">
      <div class="item-topo">
        <span class="pos">${i + 1}</span>
        <span class="item-nome">${esc(p.nome)}</span>
        <span class="item-status">${badge(p.status)}${p.invalido ? ` <span class="status st-negado" title="Precisa de ${bolao.numerosPorPessoa} números">Inválida</span>` : ""}</span>
      </div>
      <div class="item-meio">
        <div class="bolas">${bolasDe(p.numeros)}</div>
        ${adm ? `<div class="mini">${p.telefone ? `📱 ${esc(fmtTel(p.telefone))} · ` : ""}${esc(p.referencia || "")} · ${dataHora(p.criadoEm)}</div>` : ""}
      </div>
      ${adm ? acoesAdmin(p) : ""}
    </div>`).join("");
  conteudo.innerHTML = `
    
    ${bolao.fase === "encerrado" ? `<div class="aviso">Apostas encerradas.</div>` : ""}
    <div class="cartao">
      <label class="filtro"><input type="checkbox" id="negados" ${mostrarNegados ? "checked" : ""}> Mostrar apostadores com status “Negado”</label>
      ${adm ? `<label class="filtro"><input type="checkbox" id="so-aguardando" ${soAguardando ? "checked" : ""}> Mostrar só quem está “Aguardando Pagamento” (${lista.filter((p) => p.status === "aguardando_pagamento").length})</label>` : ""}
      ${!lista.length ? `<p>Nenhum apostador ainda.</p>`
        : itens.trim() ? `<div class="lista-admin">${itens}</div>` : `<p>Ninguém está aguardando pagamento agora.</p>`}
      <div id="msg"></div>
    </div>`;
  document.getElementById("negados").onchange = (e) => { mostrarNegados = e.target.checked; apostadores(); };
  const fAguardando = document.getElementById("so-aguardando");
  if (fAguardando) fAguardando.onchange = (e) => { soAguardando = e.target.checked; recemAlterados.clear(); apostadores(); };
  conteudo.querySelectorAll("[data-status]").forEach((b) => b.onclick = () => mudarStatus(b.dataset.id, b.dataset.status));
  conteudo.querySelectorAll("[data-link]").forEach((b) => b.onclick = async () => {
    await copiarTexto(linkDaAposta(b.dataset.link));
    b.textContent = "Copiado!";
    setTimeout(() => { b.textContent = "Link"; }, 1500);
  });
  conteudo.querySelectorAll("[data-excluir]").forEach((b) => b.onclick = () => excluir(b.dataset.excluir, b.dataset.nome));
  conteudo.querySelectorAll("select[data-id]").forEach((s) => s.onchange = () => mudarStatus(s.dataset.id, s.value));
}

function acoesAdmin(p) {
  const btn = (status, txt, cls = "") => `<button class="btn pequeno ${cls}" data-id="${esc(p.id)}" data-status="${status}">${txt}</button>`;
  let rapidos = "";
  if (p.status === "pendente") rapidos = btn("aguardando_pagamento", "Aprovar") + " " + btn("negado", "Negar", "perigo");
  if (p.status === "aguardando_pagamento") rapidos = btn("completo", "Pago");
  const zap = linkWhatsApp(p);
  if (zap) rapidos += ` <a class="btn pequeno zap" href="${esc(zap)}" target="_blank" rel="noopener" title="Abre o WhatsApp com a mensagem pronta. É só apertar enviar.">📲 Avisar</a>`;
  const opcoes = Object.entries(STATUS).map(([v, t]) => `<option value="${v}" ${v === p.status ? "selected" : ""}>${t}</option>`).join("");
  return `<div class="acoes-admin"><div class="rapidos">${rapidos}</div>` +
    `<select data-id="${esc(p.id)}" aria-label="Alterar status" class="sel-status">${opcoes}</select>` +
    `<button class="btn pequeno sec" data-link="${esc(p.token || "")}" title="Copiar o link da aposta para enviar à pessoa">Link</button>` +
    `<button class="btn pequeno sec" data-excluir="${esc(p.id)}" data-nome="${esc(p.nome)}" title="Excluir">Excluir</button></div>`;
}

async function excluir(id, nome) {
  if (!confirm(`Excluir o registro de ${nome}? Isso não pode ser desfeito.`)) return;
  try {
    await api("DELETE", `/api/admin/apostadores/${encodeURIComponent(id)}`);
    await apostadores();
  } catch (e) {
    document.getElementById("msg").innerHTML = `<p class="erro">${esc(e.message)}</p>`;
  }
}

// Link do WhatsApp com uma mensagem pronta para avisar a pessoa (só para aprovados e pagos).
function linkWhatsApp(p) {
  if (!p.telefone || !p.token) return "";
  const primeiro = p.nome.split(" ")[0];
  const link = linkDaAposta(p.token);
  let txt;
  if (p.status === "aguardando_pagamento") {
    txt = `Olá, ${primeiro}! Sua aposta no ${bolao.nome} foi aprovada ✅\n\n` +
      `Agora é só pagar ${reais(bolao.contribuicaoCentavos)} pelo PIX, usando o QR Code ou o código copia e cola desta página:\n${link}`;
  } else if (p.status === "completo") {
    const nums = (p.numeros || []).map((n) => String(n).padStart(2, "0")).join(", ");
    txt = `Olá, ${primeiro}! Recebemos seu pagamento de ${reais(bolao.contribuicaoCentavos)} ✅\n\n` +
      `Sua aposta no ${bolao.nome} está confirmada${nums ? ` com os números ${nums}` : ""}. Boa sorte! 🍀\n\nAcompanhe aqui:\n${link}`;
  } else return "";
  return `https://wa.me/${p.telefone}?text=${encodeURIComponent(txt)}`;
}

async function mudarStatus(id, status) {
  try {
    await api("PATCH", `/api/admin/apostadores/${encodeURIComponent(id)}`, { status });
    if (soAguardando) recemAlterados.add(id);
    await apostadores();
  } catch (e) {
    document.getElementById("msg").innerHTML = `<p class="erro">${esc(e.message)}</p>`;
  }
}

// ---------- Aposta ----------
async function aposta() {
  const d = await api("GET", apiB("/resumo"));
  d.apostas = Array.isArray(d.apostas) ? d.apostas : [];
  d.contagem = Array.isArray(d.contagem) && d.contagem.length === 60 ? d.contagem : new Array(60).fill(0);
  d.totalCentavos = d.totalCentavos || 0;
  d.completos = d.completos || 0;
  d.sobras = Array.isArray(d.sobras) ? d.sobras : [];
  const grade = d.contagem.map((q, i) => `
    <div class="num ${q ? "sel" : "vazio"}" title="${q} aposta(s)">${String(i + 1).padStart(2, "0")}${q ? `<span class="qtd">${q}</span>` : ""}</div>`).join("");
  const bolas = (nums) => (nums || []).map((n) => n == null ? `<span class="bola q">?</span>` : `<span class="bola">${String(n).padStart(2, "0")}</span>`).join("");
  const jogos = d.apostas.length
    ? d.apostas.map((a, i) => `
        <div class="cartao">
          <b>Jogo ${i + 1}</b> · ${a.quantidade} números · ${reais(a.custoCentavos)}
          <div class="bolas">${bolas(a.numeros)}</div>
        </div>`).join("")
    : `<div class="cartao"><p>Ainda não há dinheiro suficiente para um jogo (${reais(bolao.apostaSimplesCentavos)} o jogo simples).</p></div>`;
  const adm = estado.admin ? `
    <div class="cartao">
      <b>Administração</b>
      <p class="mini">Sortear encerra novas apostas e muda para “Negado” todos que estão “Pendente” ou “Aguardando Pagamento”.
      Você ainda pode alterar status depois, e os jogos são recalculados.</p>
      <div class="acoes">
        ${d.encerrado ? `<button class="btn sec" id="reabrir">Reabrir apostas</button>` : `<button class="btn" id="sortear">Sortear apostas</button>`}
      </div>
      <div id="msg"></div>
    </div>` : "";
  conteudo.innerHTML = `
    
    ${d.encerrado ? `<div class="aviso">Apostas encerradas${d.sorteadoEm ? " em " + dataHora(d.sorteadoEm) : ""}. Estes são os jogos do bolão.</div>` : ""}
    <div class="cartao">
      <div class="mini">Total arrecadado (${d.completos} ${d.completos === 1 ? "participante" : "participantes"} com status Completo)</div>
      <div class="total">${reais(d.totalCentavos)}</div>
      ${d.saldoCentavos ? `<div class="mini">Saldo que não forma um jogo: ${reais(d.saldoCentavos)}</div>` : ""}
    </div>
    ${adm}
    <div class="cartao">
      <b>Números escolhidos</b>
      <p class="mini">Quantas pessoas (com status Completo) escolheram cada número.</p>
      <div class="grade">${grade}</div>
      <div class="acoes"><a class="btn sec pequeno botao-sec" href="${urlB("/apostadores")}">👥 Ver todos os apostadores</a></div>
    </div>
    <h3>Jogos que serão feitos</h3>
    ${jogos}
    <div class="cartao">
      <b>Números não usados</b>
      <p class="mini">Escolhas que não couberam em nenhum jogo (cada escolha só entra em um jogo).</p>
      ${d.sobras.length
        ? `<div class="bolas">${d.sobras.map((x) => `<span class="sobra"><span class="bola">${String(x.numero).padStart(2, "0")}</span>${x.quantidade > 1 ? `<span class="mini">×${x.quantidade}</span>` : ""}</span>`).join("")}</div>`
        : `<p>Todos os números escolhidos entraram nos jogos.</p>`}
    </div>`;
  const sortear = document.getElementById("sortear");
  if (sortear) sortear.onclick = async () => {
    if (!confirm("Sortear agora? Novas apostas serão encerradas e quem não pagou ficará como Negado.")) return;
    try { await api("POST", `/api/admin/boloes/${encodeURIComponent(bolao.id)}/sortear`); rotear(); } catch (e) { document.getElementById("msg").innerHTML = `<p class="erro">${esc(e.message)}</p>`; }
  };
  const reabrir = document.getElementById("reabrir");
  if (reabrir) reabrir.onclick = async () => {
    if (!confirm("Reabrir as apostas? Novas pessoas poderão se registrar.")) return;
    try { await api("POST", `/api/admin/boloes/${encodeURIComponent(bolao.id)}/reabrir`); rotear(); } catch (e) { document.getElementById("msg").innerHTML = `<p class="erro">${esc(e.message)}</p>`; }
  };
}

// ---------- Admin ----------
async function admin() {
  if (estado.admin) {
    await api("POST", "/api/admin/logout");
    location.hash = "#/boloes";
    return;
  }
  conteudo.innerHTML = `
    
    <div class="cartao">
      <form id="form">
        <label for="usuario">Usuário</label>
        <input id="usuario" type="text" autocomplete="username" required>
        <label for="senha">Senha</label>
        <input id="senha" type="password" autocomplete="current-password" required>
        <div class="acoes"><button class="btn">Entrar</button></div>
        <div id="msg"></div>
      </form>
    </div>`;
  document.getElementById("form").onsubmit = async (e) => {
    e.preventDefault();
    try {
      await api("POST", "/api/admin/login", {
        usuario: document.getElementById("usuario").value,
        senha: document.getElementById("senha").value,
      });
      location.hash = bolao ? urlB("/apostadores") : "#/boloes";
    } catch (err) {
      document.getElementById("msg").innerHTML = `<p class="erro">${esc(err.message)}</p>`;
    }
  };
}

// ---------- Novo / editar bolão (admin) ----------
async function novoBolao() {
  if (!estado.admin) { location.hash = "#/admin"; return; }
  formBolao(null);
}

async function editarBolao() {
  if (!estado.admin) { location.hash = "#/admin"; return; }
  const b = await api("GET", `/api/admin/boloes/${encodeURIComponent(bolao.id)}`);
  formBolao(b);
}

function formBolao(b) {
  const v = b || { nome: "", numerosPorPessoa: 2, contribuicaoCentavos: 1200, apostaSimplesCentavos: 600, maxNumeros: 20, pix: { chave: "", nome: "", cidade: "" } };
  const campo = (id, rotulo, html, ajuda = "") => `<label for="${id}">${rotulo}</label>${html}${ajuda ? `<p class="mini">${ajuda}</p>` : ""}`;
  conteudo.innerHTML = `
    <div class="cartao">
      <form id="form-bolao">
        ${campo("f-nome", "Nome do bolão", `<input id="f-nome" type="text" maxlength="80" required value="${esc(v.nome)}">`)}
        <div class="duas-colunas">
          <div>${campo("f-qtd", "Números por pessoa", `<input id="f-qtd" type="number" min="1" max="6" required value="${v.numerosPorPessoa}">`)}</div>
          <div>${campo("f-max", "Maior jogo (números)", `<input id="f-max" type="number" min="6" max="20" required value="${v.maxNumeros}">`)}</div>
          <div>${campo("f-valor", "Valor por pessoa (R$)", `<input id="f-valor" type="number" min="0.01" step="0.01" required value="${(v.contribuicaoCentavos / 100).toFixed(2)}">`)}</div>
          <div>${campo("f-simples", "Preço do jogo simples (R$)", `<input id="f-simples" type="number" min="0.01" step="0.01" required value="${(v.apostaSimplesCentavos / 100).toFixed(2)}">`)}</div>
          <div>${campoDataHora("f-inicio", "Início", v.inicio, true)}</div>
          <div>${campoDataHora("f-fim", "Término (opcional)", v.fim, false)}</div>
        </div>
        <p class="mini">Datas no horário de Brasília. No término, as apostas encerram e os jogos são montados automaticamente.</p>
        <h3>PIX</h3>
        ${campo("f-chave", "Chave PIX", `<input id="f-chave" type="text" required value="${esc(v.pix.chave)}">`, "CPF só com números, telefone com +55, e-mail ou chave aleatória.")}
        <div class="duas-colunas">
          <div>${campo("f-pnome", "Nome do titular", `<input id="f-pnome" type="text" maxlength="25" required value="${esc(v.pix.nome)}">`)}</div>
          <div>${campo("f-cidade", "Cidade do titular", `<input id="f-cidade" type="text" maxlength="15" required value="${esc(v.pix.cidade)}">`)}</div>
        </div>
        ${b ? `<p class="mini">Atenção: mudar “Números por pessoa” faz as apostas já feitas com outra quantidade ficarem inválidas.</p>` : ""}
        <div class="acoes"><button class="btn">${b ? "Salvar alterações" : "Criar bolão"}</button></div>
        <div id="msg"></div>
      </form>
    </div>`;
  ligarCalendarios(conteudo);
  document.getElementById("form-bolao").onsubmit = async (e) => {
    e.preventDefault();
    const val = (id) => document.getElementById(id).value;
    let inicio, fim;
    try { inicio = lerDataHora("f-inicio"); fim = lerDataHora("f-fim"); } catch (err) {
      document.getElementById("msg").innerHTML = `<p class="erro">${esc(err.message)}</p>`;
      return;
    }
    const corpo = {
      nome: val("f-nome"), numerosPorPessoa: Number(val("f-qtd")), maxNumeros: Number(val("f-max")),
      contribuicao: Number(val("f-valor")), apostaSimples: Number(val("f-simples")),
      inicio, fim,
      pix: { chave: val("f-chave"), nome: val("f-pnome"), cidade: val("f-cidade") },
    };
    try {
      const r = b
        ? await api("PUT", `/api/admin/boloes/${encodeURIComponent(b.id)}`, corpo)
        : await api("POST", "/api/admin/boloes", corpo);
      location.hash = `#/b/${encodeURIComponent(r.id)}`;
    } catch (err) {
      document.getElementById("msg").innerHTML = `<p class="erro">${esc(err.message)}</p>`;
    }
  };
}
