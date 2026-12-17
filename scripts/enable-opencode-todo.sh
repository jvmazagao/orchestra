#!/usr/bin/env bash
# Liga a ferramenta experimental `todowrite` do OpenCode (flag `todo`), necessária
# para a seção "Tarefas do maestro" do plugin opencode-subagent-sidebar.
#
# Escreve `"experimental": { "todo": true }` no config do OpenCode, preservando
# comentários e formatação (usa jsonc-parser, a mesma lib que o OpenCode usa).
#
# Uso:
#   ./enable-opencode-todo.sh            # config global (~/.config/opencode)
#   ./enable-opencode-todo.sh --project  # config do projeto (diretório atual)
#   ./enable-opencode-todo.sh --disable  # volta a desligar (todo: false)
#   ./enable-opencode-todo.sh --dry-run  # mostra o resultado sem gravar
#
# Requisitos: node >= 18 e npm (só na primeira execução, para baixar o jsonc-parser).
set -euo pipefail

scope="global"
value="true"
dry_run="0"
for arg in "$@"; do
  case "$arg" in
    --project) scope="project" ;;
    --disable) value="false" ;;
    --dry-run) dry_run="1" ;;
    -h|--help) sed -n '2,14p' "$0"; exit 0 ;;
    *) echo "argumento desconhecido: $arg" >&2; exit 2 ;;
  esac
done

command -v node >/dev/null || { echo "erro: node não encontrado" >&2; exit 1; }
command -v npm  >/dev/null || { echo "erro: npm não encontrado" >&2; exit 1; }

# Mesma resolução do OpenCode v2.5.0: $XDG_CONFIG_HOME/opencode ou ~/.config/opencode;
# entre opencode.json e opencode.jsonc vale o último existente; nenhum → opencode.jsonc.
if [ "$scope" = "global" ]; then
  dir="${XDG_CONFIG_HOME:-$HOME/.config}/opencode"
else
  dir="$PWD"
fi
file=""
for name in opencode.json opencode.jsonc; do
  [ -f "$dir/$name" ] && file="$dir/$name"
done
[ -n "$file" ] || file="$dir/opencode.jsonc"

# jsonc-parser num cache local, instalado uma vez só.
cache="${XDG_CACHE_HOME:-$HOME/.cache}/enable-opencode-todo"
if [ ! -d "$cache/node_modules/jsonc-parser" ]; then
  echo "instalando jsonc-parser em $cache ..."
  mkdir -p "$cache"
  npm install --silent --no-audit --no-fund --prefix "$cache" jsonc-parser@3 >/dev/null
fi

FILE="$file" VALUE="$value" DRY_RUN="$dry_run" NODE_PATH="$cache/node_modules" node <<'JS'
const fs = require("fs")
const path = require("path")
const { parse, modify, applyEdits } = require("jsonc-parser")

const file = process.env.FILE
const value = process.env.VALUE === "true"
const dryRun = process.env.DRY_RUN === "1"

const exists = fs.existsSync(file)
const text = exists ? fs.readFileSync(file, "utf8") : "{}\n"

const errors = []
const current = parse(text, errors, { allowTrailingComma: true })
if (errors.length > 0) {
  console.error(`erro: ${file} não é JSON/JSONC válido; nada foi alterado.`)
  process.exit(1)
}
if (current?.experimental?.todo === value) {
  console.log(`já está com experimental.todo = ${value} em ${file}`)
  process.exit(0)
}

const edits = modify(text, ["experimental", "todo"], value, {
  formattingOptions: { insertSpaces: true, tabSize: 2, eol: "\n" },
})
const next = applyEdits(text, edits)

if (dryRun) {
  console.log(`--- ${file} (dry-run, não gravado) ---\n${next}`)
  process.exit(0)
}

fs.mkdirSync(path.dirname(file), { recursive: true })
if (exists) {
  const backup = `${file}.bak-${new Date().toISOString().replace(/[:.]/g, "-")}`
  fs.copyFileSync(file, backup)
  console.log(`backup: ${backup}`)
}
fs.writeFileSync(file, next)
console.log(`ok: experimental.todo = ${value} em ${file}`)
JS

echo "Reinicie o OpenCode para a ferramenta todowrite ser (des)registrada."
