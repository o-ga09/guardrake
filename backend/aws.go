package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// deliveryTTL is how long a delivery is remembered.
const deliveryTTL = 7 * 24 * time.Hour

// dynamoStore keeps tasks in one table, whose key is pk. Its items are
// task#<id>, delivery#<id> and the counter of task numbers.
type dynamoStore struct {
	client *dynamodb.Client
	table  string
}

func key(pk string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": str(pk)}
}

func str(s string) types.AttributeValue { return &types.AttributeValueMemberS{Value: s} }

func num(n int64) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)}
}

// conditional turns the failure of a condition into false.
func conditional(err error) (bool, error) {
	var failed *types.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		return false, nil
	}
	return err == nil, err
}

func (s *dynamoStore) Claim(ctx context.Context, delivery string) (bool, error) {
	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.table,
		Item: map[string]types.AttributeValue{
			"pk":         str("delivery#" + delivery),
			"expires_at": num(time.Now().Add(deliveryTTL).Unix()),
		},
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	return conditional(err)
}

func (s *dynamoStore) Release(ctx context.Context, delivery string) error {
	_, err := s.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: &s.table, Key: key("delivery#" + delivery)})
	return err
}

func (s *dynamoStore) NextID(ctx context.Context) (string, error) {
	out, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 &s.table,
		Key:                       key("counter#task"),
		UpdateExpression:          aws.String("ADD last_id :one"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":one": num(1)},
		ReturnValues:              types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return "", err
	}
	n, ok := out.Attributes["last_id"].(*types.AttributeValueMemberN)
	if !ok {
		return "", errors.New("the counter is not a number")
	}
	return "task_" + n.Value, nil
}

func (s *dynamoStore) Create(ctx context.Context, r Request) error {
	now := num(time.Now().Unix())
	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.table,
		Item: map[string]types.AttributeValue{
			"pk":             str("task#" + r.TaskID),
			"status":         str(statusQueued),
			"source_channel": str(r.SourceChannel),
			"repo":           str(r.SourceMetadata.Repo),
			"branch":         str(r.SourceMetadata.Branch),
			"user_prompt":    str(r.UserPrompt),
			"created_at":     now,
			"updated_at":     now,
		},
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	return err
}

func (s *dynamoStore) Transition(ctx context.Context, id, from, to, reason string) (bool, error) {
	_, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                &s.table,
		Key:                      key("task#" + id),
		UpdateExpression:         aws.String("SET #status = :to, reason = :reason, updated_at = :now"),
		ConditionExpression:      aws.String("#status = :from"),
		ExpressionAttributeNames: map[string]string{"#status": "status"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":from": str(from), ":to": str(to), ":reason": str(reason), ":now": num(time.Now().Unix()),
		},
	})
	return conditional(err)
}

type sqsQueue struct {
	client *sqs.Client
	url    string
}

func (q *sqsQueue) Send(ctx context.Context, body string) error {
	_, err := q.client.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: &q.url, MessageBody: &body})
	return err
}

type s3Blobs struct {
	client *s3.Client
	bucket string
}

func (b *s3Blobs) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := b.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.bucket, Key: &key})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

func (b *s3Blobs) Put(ctx context.Context, key string, data []byte) error {
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.bucket, Key: &key, Body: bytes.NewReader(data)})
	return err
}
