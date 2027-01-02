package storage

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/friendsofshopware/shopmon/api/internal/httputil"
	"github.com/klauspost/compress/zstd"
)

const (
	maxDeploymentOutputBytes     = 16 << 20
	defaultS3HTTPClientTimeout   = 30 * time.Second
	defaultS3PresignTimeout      = 5 * time.Second
	defaultS3GetOutputTimeout    = 30 * time.Second
	defaultS3DeleteOutputTimeout = 10 * time.Second
)

type S3Storage struct {
	client         *s3.Client
	bucket         string
	presignTimeout time.Duration
	getTimeout     time.Duration
	deleteTimeout  time.Duration
}

func NewS3Storage(endpoint, accessKey, secretKey, bucket, region string) (*S3Storage, error) {
	cfg, err := config.LoadDefaultConfig(context.Background(),
		config.WithRegion(region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
		config.WithHTTPClient(httputil.NewHTTPClient(httputil.WithTimeout(defaultS3HTTPClientTimeout))),
	)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
			o.UsePathStyle = true
		}
	})

	return &S3Storage{
		client:         client,
		bucket:         bucket,
		presignTimeout: defaultS3PresignTimeout,
		getTimeout:     defaultS3GetOutputTimeout,
		deleteTimeout:  defaultS3DeleteOutputTimeout,
	}, nil
}

func (s *S3Storage) PresignUpload(ctx context.Context, deploymentID int) (string, error) {
	key := fmt.Sprintf("deployments/%d/output.zst", deploymentID)
	ctx, cancel := context.WithTimeout(ctx, s.presignTimeout)
	defer cancel()

	presignClient := s3.NewPresignClient(s.client)
	req, err := presignClient.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(1*time.Hour))
	if err != nil {
		return "", fmt.Errorf("presign upload: %w", err)
	}

	return req.URL, nil
}

func (s *S3Storage) GetDeploymentOutput(ctx context.Context, deploymentID int) (string, error) {
	key := fmt.Sprintf("deployments/%d/output.zst", deploymentID)
	ctx, cancel := context.WithTimeout(ctx, s.getTimeout)
	defer cancel()

	resp, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return "", fmt.Errorf("get object: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	decoder, err := zstd.NewReader(resp.Body, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxDeploymentOutputBytes))
	if err != nil {
		return "", fmt.Errorf("create zstd decoder: %w", err)
	}
	defer decoder.Close()

	data, err := io.ReadAll(io.LimitReader(decoder, maxDeploymentOutputBytes+1))
	if err != nil {
		return "", fmt.Errorf("read decompressed data: %w", err)
	}

	if len(data) > maxDeploymentOutputBytes {
		return "", fmt.Errorf("deployment output exceeds %d bytes", maxDeploymentOutputBytes)
	}
	return string(data), nil
}

func (s *S3Storage) DeleteDeploymentOutput(ctx context.Context, deploymentID int) error {
	key := fmt.Sprintf("deployments/%d/output.zst", deploymentID)
	ctx, cancel := context.WithTimeout(ctx, s.deleteTimeout)
	defer cancel()

	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
	}

	return nil
}
