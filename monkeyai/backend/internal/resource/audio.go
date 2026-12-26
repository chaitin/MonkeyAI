package resource

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// AudioStore 将模型的出站策略限定在本次操作，签名时直接使用百炼可达的地址。
func (s *S3) AudioStore(endpoint string, transport http.RoundTripper) (*S3, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || transport == nil {
		return nil, errors.New("语音对象存储必须配置可访问的 HTTPS 端点和网络策略")
	}
	opts := s.client.Options()
	opts.BaseEndpoint = aws.String(strings.TrimSuffix(endpoint, "/"))
	opts.HTTPClient = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &S3{client: s3.New(opts), bucket: s.bucket}, nil
}
