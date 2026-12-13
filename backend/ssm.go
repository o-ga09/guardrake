package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// ssmSecret is one SecureString of Parameter Store.
type ssmSecret struct {
	client *ssm.Client
	name   string
}

func (s *ssmSecret) Get(ctx context.Context) (string, error) {
	out, err := s.client.GetParameter(ctx, &ssm.GetParameterInput{Name: &s.name, WithDecryption: aws.Bool(true)})
	var missing *ssmtypes.ParameterNotFound
	if errors.As(err, &missing) {
		return "", errNoToken
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", s.name, err)
	}
	return aws.ToString(out.Parameter.Value), nil
}

func (s *ssmSecret) Put(ctx context.Context, value string) error {
	_, err := s.client.PutParameter(ctx, &ssm.PutParameterInput{
		Name: &s.name, Value: &value, Type: ssmtypes.ParameterTypeSecureString, Overwrite: aws.Bool(true),
	})
	return err
}

func (s *ssmSecret) Delete(ctx context.Context) error {
	_, err := s.client.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: &s.name})
	var missing *ssmtypes.ParameterNotFound
	if errors.As(err, &missing) {
		return nil
	}
	return err
}
