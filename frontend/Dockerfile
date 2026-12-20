# ─── Build Stage ─────────────────────────────────────────────────────
FROM node:22 AS builder

WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

# ─── Runtime Stage ───────────────────────────────────────────────────
FROM node:22-slim

WORKDIR /app

RUN groupadd --system --gid 1001 nodejs
RUN useradd --system --uid 1001 nextjs

COPY --from=builder /app/public ./public
COPY --from=builder --chown=nextjs:nodejs /app/.next/standalone ./
COPY --from=builder --chown=nextjs:nodejs /app/.next/static ./.next/static

USER nextjs

EXPOSE 3000
ENV PORT=3000
ENV HOSTNAME="0.0.0.0"
# Address of the UptimeHub master; the frontend forwards /api requests there
ENV API_URL=http://localhost:8080

CMD ["node", "server.js"]
