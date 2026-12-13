package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// deliveryTTL is how long a delivery is remembered.
const deliveryTTL = 7 * 24 * time.Hour

// dynamoStore keeps tasks in one table, whose key is pk. Its items are
// task#<id>, delivery#<id>, setting#<name>, audit#<time> and the counter of
// task numbers.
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
	item, err := attributevalue.MarshalMap(newTaskRecord(r, time.Now()))
	if err != nil {
		return err
	}
	_, err = s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           &s.table,
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	return err
}

func (s *dynamoStore) Update(ctx context.Context, id string, from []string, set map[string]any) (bool, error) {
	names := map[string]string{"#status": "status", "#updated": "updated_at"}
	values := map[string]types.AttributeValue{":updated": num(time.Now().Unix())}
	update := "SET #updated = :updated"
	for i, name := range slices.Sorted(maps.Keys(set)) {
		value, err := attributevalue.Marshal(set[name])
		if err != nil {
			return false, err
		}
		n := strconv.Itoa(i)
		// #status is the one name that two expressions share.
		placeholder := "#a" + n
		if name == "status" {
			placeholder = "#status"
		} else {
			names[placeholder] = name
		}
		values[":a"+n] = value
		update += ", " + placeholder + " = :a" + n
	}
	var states []string
	for i, state := range from {
		key := ":from" + strconv.Itoa(i)
		values[key] = str(state)
		states = append(states, key)
	}
	_, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 &s.table,
		Key:                       key("task#" + id),
		UpdateExpression:          &update,
		ConditionExpression:       aws.String("#status IN (" + strings.Join(states, ", ") + ")"),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
	})
	return conditional(err)
}

func (s *dynamoStore) Get(ctx context.Context, id string) (taskRecord, bool, error) {
	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &s.table, Key: key("task#" + id), ConsistentRead: aws.Bool(true),
	})
	if err != nil || out.Item == nil {
		return taskRecord{}, false, err
	}
	var r taskRecord
	err = attributevalue.UnmarshalMap(out.Item, &r)
	return r, err == nil, err
}

// scan reads every item whose key starts with prefix. The table of one
// person's tasks is small enough to be read whole.
func (s *dynamoStore) scan(ctx context.Context, prefix string, out any) error {
	pages := dynamodb.NewScanPaginator(s.client, &dynamodb.ScanInput{
		TableName:                 &s.table,
		FilterExpression:          aws.String("begins_with(pk, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":prefix": str(prefix)},
	})
	var items []map[string]types.AttributeValue
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return err
		}
		items = append(items, page.Items...)
	}
	return attributevalue.UnmarshalListOfMaps(items, out)
}

func (s *dynamoStore) List(ctx context.Context) (tasks []taskRecord, err error) {
	err = s.scan(ctx, "task#", &tasks)
	return tasks, err
}

func (s *dynamoStore) Setting(ctx context.Context, name string, out any) error {
	item, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &s.table, Key: key("setting#" + name), ConsistentRead: aws.Bool(true),
	})
	if err != nil || item.Item == nil {
		return err
	}
	value, ok := item.Item["value"].(*types.AttributeValueMemberS)
	if !ok {
		return errors.New("the setting " + name + " is not a string")
	}
	return json.Unmarshal([]byte(value.Value), out)
}

func (s *dynamoStore) PutSetting(ctx context.Context, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.table,
		Item:      map[string]types.AttributeValue{"pk": str("setting#" + name), "value": str(string(data))},
	})
	return err
}

func (s *dynamoStore) Audit(ctx context.Context, e auditEntry) error {
	now := time.Now()
	e.PK = "audit#" + strconv.FormatInt(now.UnixNano(), 10) + "#" + rand.Text()
	e.At = now.UTC().Format(time.RFC3339)
	e.ExpiresAt = now.Add(auditTTL).Unix()
	item, err := attributevalue.MarshalMap(e)
	if err != nil {
		return err
	}
	_, err = s.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: &s.table, Item: item})
	return err
}

func (s *dynamoStore) AuditLog(ctx context.Context) (entries []auditEntry, err error) {
	err = s.scan(ctx, "audit#", &entries)
	return entries, err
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
		// Without s3:ListBucket a missing object reads as denied; the roles
		// that care have it.
		var missing *s3types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, fmt.Errorf("%s: %w", key, fs.ErrNotExist)
		}
		return nil, err
	}
	return out.Body, nil
}

func (b *s3Blobs) Put(ctx context.Context, key string, data []byte) error {
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.bucket, Key: &key, Body: bytes.NewReader(data)})
	return err
}
