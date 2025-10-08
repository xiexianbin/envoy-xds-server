#!/bin/bash

# Generate CA key and certificate
openssl genrsa -out ca.key 4096
openssl req -new -x509 -key ca.key -sha256 -subj "/C=US/ST=CA/O=XDS/CN=XDS-CA" -days 365 -out ca.crt

# Generate server key and certificate signing request
openssl genrsa -out xds-server.key 4096
openssl req -new -key xds-server.key -out xds-server.csr -config <(
cat <<EOF
[req]
default_bits = 4096
prompt = no
distinguished_name = req_distinguished_name
req_extensions = req_ext

[req_distinguished_name]
C=US
ST=CA
O=XDS
CN=xds-server

[req_ext]
subjectAltName = @alt_names

[alt_names]
DNS.1=xds-server
DNS.2=localhost
DNS.3=host.docker.internal
IP.1=127.0.0.1
IP.2=::1
EOF
)

# Generate server certificate signed by CA
openssl x509 -req -in xds-server.csr -CA ca.crt -CAkey ca.key -CAcreateserial -out xds-server.crt -days 365 -sha256 -extensions req_ext -extfile <(
cat <<EOF
[req_ext]
subjectAltName = @alt_names

[alt_names]
DNS.1=xds-server
DNS.2=localhost
DNS.3=host.docker.internal
IP.1=127.0.0.1
IP.2=::1
EOF
)

# Clean up CSR file
rm xds-server.csr

echo "Certificates generated successfully:"
echo "- CA Certificate: ca.crt"
echo "- Server Certificate: xds-server.crt"
echo "- Server Private Key: xds-server.key"
