package sshconn

import (
	"crypto/x509"

	"github.com/natikchhabra/boottop/internal/deploy"
)

func marshalKey(m *deploy.Material) ([]byte, error) { return x509.MarshalPKCS8PrivateKey(m.Key) }
