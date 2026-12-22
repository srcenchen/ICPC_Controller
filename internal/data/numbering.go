package data

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

const ManualNumberKey = "manual_numbering"

var ErrNumberTaken = errors.New("该编号已被占用，请选择其他编号")
var ErrNoTemporaryNumber = errors.New("临时编号 9000–9999 已用完，请先完成登记或清理离线设备")

// previous_number = -1 means confirmed, 0 means a newly arrived machine.
// Known machines retain their former number until they confirm a new one.
func (r *SettingsRepo) SetManualNumbering(enabled bool) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRow("SELECT COALESCE((SELECT value FROM settings WHERE key=?),'false')", ManualNumberKey).Scan(&current); err != nil {
		return err
	}
	if current == strconv.FormatBool(enabled) {
		return nil
	}
	rows, err := tx.Query("SELECT assigned_id,previous_number FROM devices ORDER BY id")
	if err != nil {
		return err
	}
	taken := map[int]bool{}
	moves := map[int]int{}
	var pending []int
	for rows.Next() {
		var id, previous int
		if err = rows.Scan(&id, &previous); err != nil {
			rows.Close()
			return err
		}
		if enabled {
			if len(moves) >= 1000 {
				rows.Close()
				return ErrNoTemporaryNumber
			}
			moves[id] = 9000 + len(moves)
		} else if previous >= 0 {
			moves[id] = previous
			pending = append(pending, id)
		} else {
			taken[id] = true
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if !enabled {
		var next int
		if err = tx.QueryRow("SELECT COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key='device_id_start'),1)").Scan(&next); err != nil {
			return err
		}
		for _, id := range pending {
			prev := moves[id]
			if prev > 0 && !taken[prev] {
				taken[prev] = true
			} else {
				moves[id] = 0
			}
		}
		for _, id := range pending {
			if moves[id] != 0 {
				continue
			}
			for taken[next] {
				next++
			}
			taken[next] = true
			moves[id] = next
		}
	}
	if enabled {
		if _, err = tx.Exec("UPDATE devices SET previous_number=assigned_id,connected=0"); err != nil {
			return err
		}
	} else {
		if _, err = tx.Exec("UPDATE devices SET previous_number=-1 WHERE previous_number>=0"); err != nil {
			return err
		}
	}
	if err = renumber(tx, moves); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)", ManualNumberKey, strconv.FormatBool(enabled)); err != nil {
		return err
	}
	return tx.Commit()
}

// Move references in two phases so swaps and cycles never collide. Keep
// check-in records, operation history and pending schedules on the same PC.
func renumber(tx *sql.Tx, moves map[int]int) error {
	if len(moves) == 0 {
		return nil
	}
	for phase := 0; phase < 2; phase++ {
		for old, dest := range moves {
			if old == dest {
				continue
			}
			from, to := old, -old
			if phase == 1 {
				from, to = -old, dest
			}
			for _, stmt := range []string{
				"UPDATE devices SET assigned_id=? WHERE assigned_id=?",
				"UPDATE device_events SET assigned_id=? WHERE assigned_id=?",
				"UPDATE command_log SET target_id=? WHERE target_id=?",
				"UPDATE OR REPLACE snapshot_deliveries SET target_id=CAST(? AS TEXT) WHERE target_kind='device' AND target_id=CAST(? AS TEXT)",
			} {
				if _, err := tx.Exec(stmt, to, from); err != nil {
					return err
				}
			}
		}
	}
	rows, err := tx.Query("SELECT id,target_ids FROM power_schedules WHERE status='pending' AND target_type!='all'")
	if err != nil {
		return err
	}
	changes := map[int64]string{}
	for rows.Next() {
		var key int64
		var raw string
		if err = rows.Scan(&key, &raw); err != nil {
			rows.Close()
			return err
		}
		var ids []int
		if err = json.Unmarshal([]byte(raw), &ids); err != nil {
			rows.Close()
			return err
		}
		for i, id := range ids {
			if n, ok := moves[id]; ok {
				ids[i] = n
			}
		}
		b, _ := json.Marshal(ids)
		changes[key] = string(b)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for key, raw := range changes {
		if _, err = tx.Exec("UPDATE power_schedules SET target_ids=? WHERE id=?", raw, key); err != nil {
			return err
		}
	}
	return nil
}

func (r *DeviceRepo) ConfirmNumber(temp, number int, identity string) error {
	return r.setNumber(temp, number, identity, true)
}

// ChangeNumber keeps the old number until the replacement can be committed.
func (r *DeviceRepo) ChangeNumber(current, number int, identity string) error {
	return r.setNumber(current, number, identity, false)
}

func (r *DeviceRepo) setNumber(temp, number int, identity string, pending bool) error {
	if number < 1 || number > 8999 {
		return fmt.Errorf("请输入 1–8999 之间的编号")
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE devices SET previous_number=-1,connected=0
        WHERE assigned_id=? AND identity_key=? AND (previous_number>=0)=? AND EXISTS(SELECT 1 FROM settings WHERE key=? AND value='true')`, temp, identity, pending, ManualNumberKey)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("编号登记已失效，请重连")
	}
	var used int
	if err = tx.QueryRow("SELECT COUNT(*) FROM devices WHERE assigned_id=?", number).Scan(&used); err != nil {
		return err
	}
	if used != 0 {
		return ErrNumberTaken
	}
	if err = renumber(tx, map[int]int{temp: number}); err != nil {
		return err
	}
	return tx.Commit()
}
