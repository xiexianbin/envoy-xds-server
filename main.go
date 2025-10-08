package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"fmt"
	"log"
	"math/big"
	"os"
	"os/signal"
	"syscall"
	"time"

	"xds-server/pkg/server"
)

func main() {
	var (
		xdsAddr = flag.String("xds-addr", ":18000", "xDS server address")
		nodeID  = flag.String("node-id", "test-node", "Node ID for Envoy")
		tlsMode = flag.Bool("tls", false, "Enable TLS for xDS server")
	)
	flag.Parse()

	xdsServer := server.NewXDSServer()

	// 启动配置监听
	xdsServer.WatchNode(*nodeID)

	// 启动服务器
	go func() {
		if *tlsMode {
			cert, err := loadCert()
			if err != nil {
				log.Fatalf("Failed to load xDS server certificate: %v", err)
				// 生成自签发证书用于 xDS 服务器
				cert, err = generateXDSClientCert()
				if err != nil {
					log.Fatalf("Failed to generate xDS server certificate: %v", err)
				}
			}

			if err := xdsServer.StartTLS(*xdsAddr, cert.CertFile, cert.KeyFile); err != nil {
				log.Fatalf("xDS server with TLS failed: %v", err)
			}
		} else {
			if err := xdsServer.Start(*xdsAddr); err != nil {
				log.Fatalf("xDS server failed: %v", err)
			}
		}
	}()

	// 等待中断信号
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("Shutting down xDS server...")
	xdsServer.Stop()
}

// 证书文件结构
type CertFiles struct {
	CertFile string
	KeyFile  string
}

// 加载证书文件
func loadCert() (*CertFiles, error) {
	certFile := "xds-server.crt"
	keyFile := "xds-server.key"

	// 检查证书文件是否存在
	if _, err := os.Stat(certFile); os.IsNotExist(err) {
		return nil, fmt.Errorf("certificate file %s does not exist", certFile)
	}

	// 检查私钥文件是否存在
	if _, err := os.Stat(keyFile); os.IsNotExist(err) {
		return nil, fmt.Errorf("private key file %s does not exist", keyFile)
	}

	// 验证证书文件格式
	certData, err := os.ReadFile(certFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read certificate file: %v", err)
	}

	certBlock, _ := pem.Decode(certData)
	if certBlock == nil {
		return nil, fmt.Errorf("failed to decode PEM block from certificate file")
	}

	if certBlock.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("invalid certificate type: %s", certBlock.Type)
	}

	// 验证私钥文件格式
	keyData, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read private key file: %v", err)
	}

	keyBlock, _ := pem.Decode(keyData)
	if keyBlock == nil {
		return nil, fmt.Errorf("failed to decode PEM block from private key file")
	}

	if keyBlock.Type != "RSA PRIVATE KEY" && keyBlock.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("invalid private key type: %s", keyBlock.Type)
	}

	return &CertFiles{
		CertFile: certFile,
		KeyFile:  keyFile,
	}, nil
}

// 生成 xDS 服务器证书
func generateXDSClientCert() (*CertFiles, error) {
	// 生成私钥
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}

	// 设置证书模板
	template := x509.Certificate{
		SerialNumber: big.NewInt(time.Now().Unix()),
		Subject: pkix.Name{
			Organization: []string{"xDS Server"},
			CommonName:   "xds-server",
		},
		NotBefore: time.Now(),
		NotAfter:  time.Now().Add(365 * 24 * time.Hour), // 1 year

		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	// 自签名证书
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return nil, err
	}

	// 保存证书文件
	certFile := "xds-server.crt"
	keyFile := "xds-server.key"

	certOut, err := os.Create(certFile)
	if err != nil {
		return nil, err
	}
	defer certOut.Close()

	if err := pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: certDER}); err != nil {
		return nil, err
	}

	keyOut, err := os.Create(keyFile)
	if err != nil {
		return nil, err
	}
	defer keyOut.Close()

	if err := pem.Encode(keyOut, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey)}); err != nil {
		return nil, err
	}

	return &CertFiles{CertFile: certFile, KeyFile: keyFile}, nil
}
