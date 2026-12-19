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
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	sfntypes "github.com/aws/aws-sdk-go-v2/service/sfn/types"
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
	sets := []string{"#updated = :updated"}
	var removes []string
	for i, name := range slices.Sorted(maps.Keys(set)) {
		n := strconv.Itoa(i)
		// #status is the one name that two expressions share.
		placeholder := "#a" + n
		if name == "status" {
			placeholder = "#status"
		} else {
			names[placeholder] = name
		}
		if set[name] == nil {
			removes = append(removes, placeholder)
			continue
		}
		value, err := attributevalue.Marshal(set[name])
		if err != nil {
			return false, err
		}
		values[":a"+n] = value
		sets = append(sets, placeholder+" = :a"+n)
	}
	update := "SET " + strings.Join(sets, ", ")
	if len(removes) > 0 {
		update += " REMOVE " + strings.Join(removes, ", ")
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

func (s *dynamoStore) ClaimAutofix(ctx context.Context, id, sha string, set map[string]any) (bool, error) {
	names := map[string]string{"#updated": "updated_at"}
	values := map[string]types.AttributeValue{
		":updated": num(time.Now().Unix()),
		":wait_ci": str(waitKindCI),
		":sha":     str(sha),
	}
	sets := []string{"#updated = :updated"}
	var removes []string
	for i, name := range slices.Sorted(maps.Keys(set)) {
		n := strconv.Itoa(i)
		placeholder := "#a" + n
		names[placeholder] = name
		if set[name] == nil {
			removes = append(removes, placeholder)
			continue
		}
		value, err := attributevalue.Marshal(set[name])
		if err != nil {
			return false, err
		}
		values[":a"+n] = value
		sets = append(sets, placeholder+" = :a"+n)
	}
	update := "SET " + strings.Join(sets, ", ")
	if len(removes) > 0 {
		update += " REMOVE " + strings.Join(removes, ", ")
	}
	_, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 &s.table,
		Key:                       key("task#" + id),
		UpdateExpression:          &update,
		ConditionExpression:       aws.String("wait_kind = :wait_ci AND head_sha = :sha AND (attribute_not_exists(last_autofix_sha) OR last_autofix_sha <> :sha)"),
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

func (s *dynamoStore) DailyUsage(ctx context.Context, date string) (dailyUsage, error) {
	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &s.table, Key: key("usage#" + date), ConsistentRead: aws.Bool(true),
	})
	if err != nil || out.Item == nil {
		return dailyUsage{PK: "usage#" + date}, err
	}
	var d dailyUsage
	err = attributevalue.UnmarshalMap(out.Item, &d)
	return d, err
}

func (s *dynamoStore) AddDailyUsage(ctx context.Context, date string, u taskUsage) (dailyUsage, error) {
	var inTok, outTok, ccTok, crTok int64
	for _, c := range u.Models {
		inTok += c.InputTokens
		outTok += c.OutputTokens
		ccTok += c.CacheCreationTokens
		crTok += c.CacheReadTokens
	}
	unknownRuns := int64(0)
	if u.TotalTokens > 0 && !u.CostKnown {
		unknownRuns = 1
	}
	out, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &s.table,
		Key:       key("usage#" + date),
		UpdateExpression: aws.String(
			"ADD input_tokens :in, output_tokens :out, cache_creation_tokens :cc, cache_read_tokens :cr, " +
				"total_tokens :tot, cost_micros_usd :cost, cost_unknown_runs :unk SET expires_at = :ttl",
		),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":in":   num(inTok),
			":out":  num(outTok),
			":cc":   num(ccTok),
			":cr":   num(crTok),
			":tot":  num(u.TotalTokens),
			":cost": num(u.CostMicrosUSD),
			":unk":  num(unknownRuns),
			":ttl":  num(time.Now().Add(auditTTL).Unix()),
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if err != nil {
		return dailyUsage{}, err
	}
	var d dailyUsage
	err = attributevalue.UnmarshalMap(out.Attributes, &d)
	return d, err
}

func (s *dynamoStore) MarkDailyWarned(ctx context.Context, date string) (bool, error) {
	_, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.table,
		Key:                 key("usage#" + date),
		UpdateExpression:    aws.String("SET warned_80 = :yes, expires_at = :ttl"),
		ConditionExpression: aws.String("attribute_not_exists(warned_80) OR warned_80 = :no"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":yes": &types.AttributeValueMemberBOOL{Value: true},
			":no":  &types.AttributeValueMemberBOOL{Value: false},
			":ttl": num(time.Now().Add(auditTTL).Unix()),
		},
	})
	return conditional(err)
}

func (s *dynamoStore) RecordBlockedEgress(ctx context.Context, host, taskID, repo string, count int, at time.Time) error {
	h := normalizeHost(host)
	if h == "" || !domainName.MatchString(h) {
		return nil
	}
	if count < 1 {
		count = 1
	}
	unix := at.Unix()
	req := egressRequest{
		PK:          "egress#" + h,
		Host:        h,
		Status:      egressStatusPending,
		FirstTaskID: taskID,
		FirstRepo:   repo,
		LastTaskID:  taskID,
		LastRepo:    repo,
		Count:       count,
		FirstSeenAt: unix,
		LastSeenAt:  unix,
	}
	item, err := attributevalue.MarshalMap(req)
	if err != nil {
		return err
	}
	_, err = s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           &s.table,
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	created, err := conditional(err)
	if err != nil || created {
		return err
	}
	// Existing record: reopen to pending unless it was explicitly denied by a human.
	_, err = s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.table,
		Key:                 key("egress#" + h),
		UpdateExpression:    aws.String("SET #status = :pending, last_task_id = :task, last_repo = :repo, last_seen_at = :at ADD #count :n"),
		ConditionExpression: aws.String("#status <> :denied"),
		ExpressionAttributeNames: map[string]string{
			"#status": "status",
			"#count":  "count",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pending": str(egressStatusPending),
			":denied":  str(egressStatusDenied),
			":task":    str(taskID),
			":repo":    str(repo),
			":at":      num(unix),
			":n":       num(int64(count)),
		},
	})
	updated, err := conditional(err)
	if err != nil || updated {
		return err
	}
	// Keep status="denied" while still incrementing count and updating last seen info.
	_, err = s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:        &s.table,
		Key:              key("egress#" + h),
		UpdateExpression: aws.String("SET last_task_id = :task, last_repo = :repo, last_seen_at = :at ADD #count :n"),
		ExpressionAttributeNames: map[string]string{
			"#count": "count",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":task": str(taskID),
			":repo": str(repo),
			":at":   num(unix),
			":n":    num(int64(count)),
		},
	})
	return err
}

func (s *dynamoStore) ListEgressRequests(ctx context.Context) (reqs []egressRequest, err error) {
	err = s.scan(ctx, "egress#", &reqs)
	return reqs, err
}

func (s *dynamoStore) GetEgressRequest(ctx context.Context, host string) (egressRequest, bool, error) {
	h := normalizeHost(host)
	if h == "" {
		return egressRequest{}, false, nil
	}
	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &s.table, Key: key("egress#" + h), ConsistentRead: aws.Bool(true),
	})
	if err != nil || out.Item == nil {
		return egressRequest{}, false, err
	}
	var r egressRequest
	err = attributevalue.UnmarshalMap(out.Item, &r)
	return r, err == nil, err
}

func (s *dynamoStore) PutEgressRequest(ctx context.Context, req egressRequest) error {
	h := normalizeHost(req.Host)
	req.PK = "egress#" + h
	req.Host = h
	item, err := attributevalue.MarshalMap(req)
	if err != nil {
		return err
	}
	_, err = s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &s.table,
		Item:      item,
	})
	return err
}

func (s *dynamoStore) AddTaskAllowedDomain(ctx context.Context, taskID, host string) (bool, error) {
	task, ok, err := s.Get(ctx, taskID)
	if err != nil || !ok {
		return false, err
	}
	domains := appendUniqueDomain(task.AllowedDomains, host)
	val, err := attributevalue.Marshal(domains)
	if err != nil {
		return false, err
	}
	_, err = s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.table,
		Key:                 key("task#" + taskID),
		UpdateExpression:    aws.String("SET allowed_domains = :domains, updated_at = :now"),
		ConditionExpression: aws.String("attribute_exists(pk)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":domains": val,
			":now":     num(time.Now().Unix()),
		},
	})
	return conditional(err)
}

func (s *dynamoStore) IncrementTriggerRun(ctx context.Context, channel, date string) (int, error) {
	out, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:        &s.table,
		Key:              key("trigger_run#" + channel + "#" + date),
		UpdateExpression: aws.String("ADD run_count :one SET expires_at = :ttl"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":one": num(1),
			":ttl": num(time.Now().Add(auditTTL).Unix()),
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if err != nil {
		return 0, err
	}
	n, ok := out.Attributes["run_count"].(*types.AttributeValueMemberN)
	if !ok {
		return 0, errors.New("trigger run_count is not a number")
	}
	return strconv.Atoi(n.Value)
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

// sfnFlow runs tasks on an AWS Step Functions Standard state machine.
type sfnFlow struct {
	client *sfn.Client
	arn    string
}

func (f *sfnFlow) Start(ctx context.Context, name string, input any) error {
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}
	_, err = f.client.StartExecution(ctx, &sfn.StartExecutionInput{
		StateMachineArn: &f.arn,
		Name:            &name,
		Input:           aws.String(string(data)),
	})
	var exists *sfntypes.ExecutionAlreadyExists
	if errors.As(err, &exists) {
		return nil
	}
	return err
}

func staleToken(err error) error {
	var timedOut *sfntypes.TaskTimedOut
	var invalid *sfntypes.InvalidToken
	var missing *sfntypes.TaskDoesNotExist
	if errors.As(err, &timedOut) || errors.As(err, &invalid) || errors.As(err, &missing) {
		return fmt.Errorf("%w: %w", errStaleToken, err)
	}
	return err
}

func (f *sfnFlow) Resume(ctx context.Context, token string, output any) error {
	data, err := json.Marshal(output)
	if err != nil {
		return err
	}
	_, err = f.client.SendTaskSuccess(ctx, &sfn.SendTaskSuccessInput{
		TaskToken: &token,
		Output:    aws.String(string(data)),
	})
	return staleToken(err)
}

func (f *sfnFlow) Fail(ctx context.Context, token, cause string) error {
	if len(cause) > 32_768 {
		cause = cause[:32_768]
	}
	_, err := f.client.SendTaskFailure(ctx, &sfn.SendTaskFailureInput{
		TaskToken: &token,
		Error:     aws.String("TaskFailed"),
		Cause:     aws.String(cause),
	})
	return staleToken(err)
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
