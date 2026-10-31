# Per-node agent: collector + local view + dashboard in one binary. Based on
# the FRR image so vtysh is available; it talks to the FRR container's daemons
# through the shared /var/run/frr volume.
FROM node:22-alpine AS web
WORKDIR /web
COPY dashboard/package.json dashboard/package-lock.json ./
RUN npm ci
COPY dashboard/ ./
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/agent ./cmd/agent

FROM quay.io/frrouting/frr:10.2.1
COPY --from=build /out/agent /usr/local/bin/agent
COPY --from=web /web/dist /usr/share/frr-metrics/dashboard
ENV DASHBOARD_DIR=/usr/share/frr-metrics/dashboard
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/agent"]
