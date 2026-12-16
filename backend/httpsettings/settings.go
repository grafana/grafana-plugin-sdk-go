package httpsettings

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v4/backend/httpclient"
)

// settings holds the HTTP settings decoded from a resource's spec.jsonData and decrypted secure values.
type settings struct {
	Access            string
	URL               string
	BasicAuthEnabled  bool
	BasicAuthUser     string
	BasicAuthPassword string
	Header            http.Header

	Timeout               time.Duration
	DialTimeout           time.Duration
	KeepAlive             time.Duration
	TLSHandshakeTimeout   time.Duration
	ExpectContinueTimeout time.Duration
	MaxConnsPerHost       int
	MaxIdleConns          int
	MaxIdleConnsPerHost   int
	IdleConnTimeout       time.Duration

	TLSClientAuth     bool
	TLSAuthWithCACert bool
	TLSSkipVerify     bool
	TLSServerName     string
	TLSCACert         string
	TLSClientCert     string
	TLSClientKey      string

	SigV4Auth          bool
	SigV4Region        string
	SigV4AssumeRoleARN string
	SigV4AuthType      string
	SigV4ExternalID    string
	SigV4Profile       string
	SigV4AccessKey     string
	SigV4SecretKey     string
	SigV4SessionToken  string

	JSONData       map[string]any
	SecureJSONData map[string]string
}

// options returns the httpclient.Options for s.
func (s *settings) options() httpclient.Options {
	opts := httpclient.Options{
		Header:        s.Header,
		Labels:        map[string]string{},
		CustomOptions: map[string]any{},
	}

	opts.Timeouts = &httpclient.TimeoutOptions{
		Timeout:               s.Timeout,
		DialTimeout:           s.DialTimeout,
		KeepAlive:             s.KeepAlive,
		TLSHandshakeTimeout:   s.TLSHandshakeTimeout,
		ExpectContinueTimeout: s.ExpectContinueTimeout,
		MaxConnsPerHost:       s.MaxConnsPerHost,
		MaxIdleConns:          s.MaxIdleConns,
		MaxIdleConnsPerHost:   s.MaxIdleConnsPerHost,
		IdleConnTimeout:       s.IdleConnTimeout,
	}

	if s.BasicAuthEnabled {
		opts.BasicAuth = &httpclient.BasicAuthOptions{
			User:     s.BasicAuthUser,
			Password: s.BasicAuthPassword,
		}
	}

	if s.TLSClientAuth || s.TLSAuthWithCACert || s.TLSSkipVerify {
		opts.TLS = &httpclient.TLSOptions{
			CACertificate:      s.TLSCACert,
			ClientCertificate:  s.TLSClientCert,
			ClientKey:          s.TLSClientKey,
			InsecureSkipVerify: s.TLSSkipVerify,
			ServerName:         s.TLSServerName,
		}
	}

	if s.SigV4Auth {
		opts.SigV4 = &httpclient.SigV4Config{
			AuthType:      s.SigV4AuthType,
			Profile:       s.SigV4Profile,
			AccessKey:     s.SigV4AccessKey,
			SecretKey:     s.SigV4SecretKey,
			SessionToken:  s.SigV4SessionToken,
			AssumeRoleARN: s.SigV4AssumeRoleARN,
			ExternalID:    s.SigV4ExternalID,
			Region:        s.SigV4Region,
		}
	}

	return opts
}

// jsonSettings contains the HTTP fields in spec.jsonData. Unknown plugin fields are preserved separately.
type jsonSettings struct {
	Access                string  `json:"access"`
	URL                   string  `json:"url"`
	BasicAuthEnabled      bool    `json:"basicAuth"`
	BasicAuthUser         string  `json:"basicAuthUser"`
	TLSClientAuth         bool    `json:"tlsAuth"`
	TLSAuthWithCACert     bool    `json:"tlsAuthWithCACert"`
	TLSSkipVerify         bool    `json:"tlsSkipVerify"`
	TLSServerName         string  `json:"serverName"`
	SigV4Auth             bool    `json:"sigV4Auth"`
	SigV4Region           string  `json:"sigV4Region"`
	SigV4AssumeRoleARN    string  `json:"sigV4AssumeRoleArn"`
	SigV4AuthType         string  `json:"sigV4AuthType"`
	SigV4ExternalID       string  `json:"sigV4ExternalId"`
	SigV4Profile          string  `json:"sigV4Profile"`
	Timeout               float64 `json:"timeout"`
	DialTimeout           float64 `json:"dialTimeout"`
	KeepAlive             float64 `json:"httpKeepAlive"`
	TLSHandshakeTimeout   float64 `json:"httpTLSHandshakeTimeout"`
	ExpectContinueTimeout float64 `json:"httpExpectContinueTimeout"`
	IdleConnTimeout       float64 `json:"httpIdleConnTimeout"`
	MaxConnsPerHost       int     `json:"httpMaxConnsPerHost"`
	MaxIdleConns          int     `json:"httpMaxIdleConns"`
	MaxIdleConnsPerHost   int     `json:"httpMaxIdleConnsPerHost"`
}

func parse(jsonData []byte, secureJSONData map[string]string) (*settings, error) {
	defaults := httpclient.DefaultTimeoutOptions
	decoded := jsonSettings{Access: "proxy",
		Timeout:               defaults.Timeout.Seconds(),
		DialTimeout:           defaults.DialTimeout.Seconds(),
		KeepAlive:             defaults.KeepAlive.Seconds(),
		TLSHandshakeTimeout:   defaults.TLSHandshakeTimeout.Seconds(),
		ExpectContinueTimeout: defaults.ExpectContinueTimeout.Seconds(),
		IdleConnTimeout:       defaults.IdleConnTimeout.Seconds(),
		MaxConnsPerHost:       defaults.MaxConnsPerHost,
		MaxIdleConns:          defaults.MaxIdleConns,
		MaxIdleConnsPerHost:   defaults.MaxIdleConnsPerHost,
	}
	var dat map[string]any
	if jsonData != nil {
		// A JSON null, for the whole document or one field, keeps the default.
		if err := json.Unmarshal(jsonData, &decoded, jsonv1.MergeWithLegacySemantics(true)); err != nil {
			return nil, fmt.Errorf("HTTP settings: %w", err)
		}
		if err := json.Unmarshal(jsonData, &dat); err != nil {
			return nil, fmt.Errorf("HTTP settings: %w", err)
		}
	}
	s := &settings{
		Header: http.Header{}, JSONData: dat, SecureJSONData: secureJSONData,
		Access:                decoded.Access,
		URL:                   decoded.URL,
		BasicAuthEnabled:      decoded.BasicAuthEnabled,
		BasicAuthUser:         decoded.BasicAuthUser,
		TLSClientAuth:         decoded.TLSClientAuth,
		TLSAuthWithCACert:     decoded.TLSAuthWithCACert,
		TLSSkipVerify:         decoded.TLSSkipVerify,
		TLSServerName:         decoded.TLSServerName,
		SigV4Auth:             decoded.SigV4Auth,
		SigV4Region:           decoded.SigV4Region,
		SigV4AssumeRoleARN:    decoded.SigV4AssumeRoleARN,
		SigV4AuthType:         decoded.SigV4AuthType,
		SigV4ExternalID:       decoded.SigV4ExternalID,
		SigV4Profile:          decoded.SigV4Profile,
		Timeout:               time.Duration(decoded.Timeout) * time.Second,
		DialTimeout:           time.Duration(decoded.DialTimeout) * time.Second,
		KeepAlive:             time.Duration(decoded.KeepAlive) * time.Second,
		TLSHandshakeTimeout:   time.Duration(decoded.TLSHandshakeTimeout) * time.Second,
		ExpectContinueTimeout: time.Duration(decoded.ExpectContinueTimeout) * time.Second,
		IdleConnTimeout:       time.Duration(decoded.IdleConnTimeout) * time.Second,
		MaxConnsPerHost:       decoded.MaxConnsPerHost,
		MaxIdleConns:          decoded.MaxIdleConns,
		MaxIdleConnsPerHost:   decoded.MaxIdleConnsPerHost,
	}
	if s.BasicAuthEnabled {
		s.BasicAuthPassword = secureJSONData["basicAuthPassword"]
	}
	if s.TLSClientAuth || s.TLSAuthWithCACert {
		s.TLSCACert = secureJSONData["tlsCACert"]
		s.TLSClientCert = secureJSONData["tlsClientCert"]
		s.TLSClientKey = secureJSONData["tlsClientKey"]
	}
	if s.SigV4Auth {
		s.SigV4AccessKey = secureJSONData["sigV4AccessKey"]
		s.SigV4SecretKey = secureJSONData["sigV4SecretKey"]
		s.SigV4SessionToken = secureJSONData["sigV4SessionToken"]
	}
	for index := 1; ; index++ {
		field := fmt.Sprintf("httpHeaderName%d", index)
		value, exists := dat[field]
		if !exists {
			break
		}
		name, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("HTTP settings: %s must be a string", field)
		}
		if value, exists := secureJSONData[fmt.Sprintf("httpHeaderValue%d", index)]; exists {
			s.Header.Add(name, value)
		}
	}
	return s, nil
}
