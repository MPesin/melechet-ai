# Base image for agent workers. Agent types that need extra tools (ffmpeg, a
# language toolchain) build FROM this image.
FROM node:24-slim AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY tsconfig.json ./
COPY src ./src
RUN npm run build && npm prune --omit=dev

FROM node:24-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends git ca-certificates ripgrep python3 curl jq \
 && rm -rf /var/lib/apt/lists/*
# The Codex CLI, for agents on OpenAI's models. To move to a newer one, change
# the version and run scripts/dev/codex-check.sh.
ARG CODEX_VERSION=0.180.0
RUN npm install -g --no-audit --no-fund @openai/codex@${CODEX_VERSION} && npm cache clean --force
WORKDIR /app
COPY --from=build /app/node_modules ./node_modules
COPY --from=build /app/dist ./dist
COPY package.json ./
RUN mkdir /workspace && chown node:node /workspace
# Never root: the engine refuses to skip permission prompts as root, and the
# agent should not own the container either.
USER node
WORKDIR /workspace
ENTRYPOINT ["node", "/app/dist/main.js"]
