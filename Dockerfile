FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY data ./data
RUN CGO_ENABLED=0 go build -trimpath -o /pogocalc .

FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends tesseract-ocr tesseract-ocr-eng \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /pogocalc /usr/local/bin/pogocalc
USER nobody
ENV PORT=5002
EXPOSE 5002
CMD ["pogocalc"]
