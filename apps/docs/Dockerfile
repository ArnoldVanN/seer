# Build from the repo root: docker build -f apps/docs/Dockerfile .
# The static export is the same on every architecture, so it's built once on
# the runner's own platform instead of under emulation.
FROM --platform=$BUILDPLATFORM node:26-bookworm-slim AS build
RUN npm install -g corepack@0.37.0 && corepack enable
WORKDIR /src

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/docs/package.json apps/docs/
RUN pnpm install --frozen-lockfile --filter docs

COPY apps/docs/ apps/docs/
ARG SITE_URL=https://argus.arguscloud.app
ENV NEXT_TELEMETRY_DISABLED=1 SITE_URL=$SITE_URL
RUN cd apps/docs && pnpm build

FROM nginxinc/nginx-unprivileged:alpine
COPY --from=build /src/apps/docs/out /usr/share/nginx/html
COPY apps/docs/nginx.conf /etc/nginx/nginx.conf
EXPOSE 8080
CMD ["nginx", "-g", "daemon off;"]
