package pricing

import (
	"fmt"
	"net/http"
)

const (
	awsEC2PricingBase = "https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonEC2/current"
	awsEKSPricingURL  = "https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonEKS/current/index.json"
)

type Fetcher struct {
	client *http.Client
}

func NewFetcher() *Fetcher {
	return &Fetcher{client: &http.Client{}}
}

// FetchRegion returns the raw HTTP response for a region's price list.
// Caller must close the response body.
func (f *Fetcher) FetchRegion(region string) (*http.Response, string, error) {
	url := fmt.Sprintf("%s/%s/index.json", awsEC2PricingBase, region)
	resp, err := f.client.Get(url)
	if err != nil {
		return nil, url, fmt.Errorf("fetch %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, url, fmt.Errorf("unexpected status %d for %s", resp.StatusCode, url)
	}
	return resp, url, nil
}

// awsRegions is the list you want to ingest — trim as needed
var awsRegions = []string{
	// North America
	"us-east-1", "us-east-2", "us-west-1", "us-west-2",
	//"ca-central-1", "ca-west-1", "mx-central-1",

	// South America
	"sa-east-1",

	// Europe
	"eu-west-1", "eu-west-2", "eu-west-3", 
	//"eu-central-1", "eu-central-2", 
	//"eu-north-1", "eu-south-1", "eu-south-2",

	// Asia Pacific
	//"ap-east-1", "ap-east-2",
	"ap-south-1", "ap-south-2",
	//"ap-southeast-1", "ap-southeast-2", "ap-southeast-3", "ap-southeast-4", "ap-southeast-5", "ap-southeast-7",
	//"ap-northeast-1", "ap-northeast-2", "ap-northeast-3",

	// Middle East & Africa
	"me-south-1", "me-central-1", "af-south-1",

	// China — requires separate AWS China credentials, not accessible from standard endpoint
	//"cn-north-1", "cn-northwest-1",

	// AWS GovCloud (US Restricted)
	//"us-gov-east-1", "us-gov-west-1",
}

func (f *Fetcher) FetchEKS() (*http.Response, string, error) {
	return f.fetch(awsEKSPricingURL)
}

func (f *Fetcher) fetch(url string) (*http.Response, string, error) {
	resp, err := f.client.Get(url)
	if err != nil {
		return nil, url, fmt.Errorf("fetch %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, url, fmt.Errorf("unexpected status %d for %s", resp.StatusCode, url)
	}

	return resp, url, nil
}
