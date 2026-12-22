package config

import (
	"errors"
	"fmt"

	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/topic"
)

func msgFormatNoTopic(i int) string { return fmt.Sprintf("主题格式第 %d 条缺少主题", i) }
func msgFormatBadTopic(i int, f string) string {
	return fmt.Sprintf("主题格式第 %d 条的主题 %q 不是合法的主题过滤（+ 和 # 只能占整层，# 只能在最后）", i, f)
}
func msgFormatNoCodec(i int) string { return fmt.Sprintf("主题格式第 %d 条缺少格式", i) }
func msgFormatBadCodec(i int, err error) string {
	return fmt.Sprintf("主题格式第 %d 条：%v", i, err)
}

// TopicFormat says which codec a topic's payloads are in. 格式是设备协议的
// 属性，不随环境变：dev、staging、prod 说的是同一种协议，所以它挂在整份配置
// 上，不挂在环境上。工作台、用例、CLI 都按它编解码。
type TopicFormat struct {
	Topic string `yaml:"topic"` // MQTT 主题过滤，可以带 + 和 #
	Codec string `yaml:"codec"` // 已注册的 codec 名
}

// FormatFor is the first rule whose filter matches t, and whether there is
// one. 按顺序、先匹配的生效：MQTT 过滤之间没有说得清的「哪个更具体」（a/+/c
// 和 a/b/#），顺序是用户能看懂、能控制的规则。
func (c *Config) FormatFor(t string) (TopicFormat, bool) {
	if c == nil {
		return TopicFormat{}, false
	}
	for _, f := range c.TopicFormats {
		if topic.Match(f.Topic, t) {
			return f, true
		}
	}
	return TopicFormat{}, false
}

// CodecFor is the codec name t's payloads are in by the rules, "" when no
// rule matches.
func (c *Config) CodecFor(t string) string {
	f, _ := c.FormatFor(t)
	return f.Codec
}

func validateTopicFormats(fs []TopicFormat) error {
	for i, f := range fs {
		n := i + 1
		switch {
		case f.Topic == "":
			return errors.New(msgFormatNoTopic(n))
		case !topic.ValidFilter(f.Topic):
			return errors.New(msgFormatBadTopic(n, f.Topic))
		case f.Codec == "":
			return errors.New(msgFormatNoCodec(n))
		}
		if _, err := codec.Get(f.Codec); err != nil {
			return errors.New(msgFormatBadCodec(n, err))
		}
	}
	return nil
}
