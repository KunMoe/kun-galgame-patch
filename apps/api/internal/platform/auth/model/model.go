package model

import "time"

type User struct {
	ID              int       `json:"id"`
	IP              string    `json:"-"`
	Moemoepoint     int       `json:"moemoepoint"`
	DailyImageCount int       `json:"-"`
	DailyCheckIn    int       `json:"-"`
	DailyUploadSize int64     `json:"-"`
	LastLoginTime   string    `json:"-"`
	Created         time.Time `json:"created"`
	Updated         time.Time `json:"updated"`
}
