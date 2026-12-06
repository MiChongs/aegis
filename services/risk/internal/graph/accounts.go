package graph

import (
	"fmt"
	"strings"
	"time"
)

// AccountVIDs 图里全部登录名点的 ID。
//
// 索引建立之前写进来的点要重建索引才查得到，所以先重建一次（只扫登录名这一种点）、等任务结束再 LOOKUP。
// wait 是等重建的上限，超时返回错误，调用方跳过这次清理。
func (c *Client) AccountVIDs(wait time.Duration) ([]string, error) {
	rs, err := c.Exec("REBUILD TAG INDEX " + AccountIndex)
	if err != nil {
		return nil, err
	}
	if rs.GetRowSize() == 0 {
		return nil, fmt.Errorf("重建登录名索引没有返回任务号")
	}
	rec, err := rs.GetRowValuesByIndex(0)
	if err != nil {
		return nil, err
	}
	job := num(rec, 0)
	deadline := time.Now().Add(wait)
	for {
		status, err := c.jobStatus(job)
		if err != nil {
			return nil, err
		}
		switch status {
		case "FINISHED":
			return c.lookupAccounts()
		case "FAILED", "STOPPED":
			return nil, fmt.Errorf("重建登录名索引的任务 %d 结束于 %s", job, status)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("重建登录名索引超过 %s 还没完成（任务 %d：%s）", wait, job, status)
		}
		time.Sleep(time.Second)
	}
}

// jobStatus 后台任务的状态（QUEUE / RUNNING / FINISHED / FAILED / STOPPED）
func (c *Client) jobStatus(job int64) (string, error) {
	rs, err := c.Exec(fmt.Sprintf("SHOW JOB %d", job))
	if err != nil {
		return "", err
	}
	vals, err := rs.GetValuesByColName("Status")
	if err != nil || len(vals) == 0 {
		return "", fmt.Errorf("读不到任务 %d 的状态", job)
	}
	s, _ := vals[0].AsString()
	return strings.ToUpper(s), nil
}

func (c *Client) lookupAccounts() ([]string, error) {
	rs, err := c.Exec("LOOKUP ON account YIELD id(vertex) AS id")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, rs.GetRowSize())
	for i := 0; i < rs.GetRowSize(); i++ {
		rec, err := rs.GetRowValuesByIndex(i)
		if err != nil {
			continue
		}
		if id := str(rec, 0); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}
