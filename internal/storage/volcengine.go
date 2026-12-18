package storage

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"mfncanvas/internal/kernel"
)

// 火山引擎 TOS 通过官方 S3 兼容域名 tos-s3-<region>.volces.com 读写，复用 AWS SigV4。
// 原生域名 tos-<region>.volces.com 与 Bucket 域名在保存时换算成同地域 S3 兼容域名。
var volcengineTOSHostPattern = regexp.MustCompile(`^(?:([a-z0-9][a-z0-9-]*)\.)?tos-(?:s3-)?([a-z0-9-]+)\.(volces\.com|ivolces\.com)$`)

var volcengineTOSRegionPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)

func parseVolcengineTOSHost(hostname string) (bucket, region, domain string, ok bool) {
	match := volcengineTOSHostPattern.FindStringSubmatch(strings.TrimSuffix(strings.ToLower(hostname), "."))
	if match == nil {
		return "", "", "", false
	}
	return match[1], match[2], match[3], true
}

func volcengineTOSS3Endpoint(region string) string {
	region = strings.ToLower(strings.TrimSpace(region))
	if !volcengineTOSRegionPattern.MatchString(region) {
		return ""
	}
	return "https://tos-s3-" + region + ".volces.com"
}

func NormalizeVolcengineTOSLocation(region, endpoint, bucket string) (string, string) {
	region = strings.ToLower(strings.TrimSpace(region))
	if endpoint == "" {
		return region, volcengineTOSS3Endpoint(region)
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return region, endpoint
	}
	hostBucket, hostRegion, domain, ok := parseVolcengineTOSHost(parsed.Hostname())
	if !ok || (hostBucket != "" && hostBucket != strings.ToLower(strings.TrimSpace(bucket))) {
		return region, strings.TrimRight(endpoint, "/")
	}
	if region == "" {
		region = hostRegion
	}
	hostname := "tos-s3-" + hostRegion + "." + domain
	if port := parsed.Port(); port != "" {
		hostname = net.JoinHostPort(hostname, port)
	}
	parsed.Host = hostname
	return region, strings.TrimRight(parsed.String(), "/")
}

func ValidateVolcengineTOSLocation(region, endpoint string) error {
	region = strings.ToLower(strings.TrimSpace(region))
	if region != "" && !volcengineTOSRegionPattern.MatchString(region) {
		return kernel.BadAuthRequest("火山引擎 TOS Region 格式不正确，例如 cn-beijing")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" {
		return kernel.BadAuthRequest("火山引擎 TOS Endpoint 格式不正确")
	}
	hostBucket, hostRegion, _, official := parseVolcengineTOSHost(parsed.Hostname())
	if !official {
		return kernel.BadAuthRequest("火山引擎 TOS 仅支持官方 Endpoint（tos-s3-<地域>.volces.com），其他服务请选择 S3 兼容存储")
	}
	if hostBucket != "" {
		return kernel.BadAuthRequest("火山引擎 TOS Endpoint 中的 Bucket 与配置不一致")
	}
	if region == "" {
		return kernel.BadAuthRequest("请填写火山引擎 TOS Region")
	}
	if hostRegion != region {
		return kernel.BadAuthRequest("火山引擎 TOS Region 与 Endpoint 地域不一致")
	}
	return nil
}

func volcengineTOSInternalEndpoint(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	_, _, domain, ok := parseVolcengineTOSHost(parsed.Hostname())
	return ok && domain == "ivolces.com"
}

func usesS3Protocol(provider string) bool {
	return provider == ProviderS3 || provider == ProviderVolcengine
}
