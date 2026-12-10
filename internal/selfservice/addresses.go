package selfservice

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

const maxLabelLen = 64

// AddressEntry is an address together with the accesses granted to it.
// Unsaved entries (seen only in applications) have ID 0.
type AddressEntry struct {
	store.Address
	Accesses []Access `json:"accesses"`
}

// AddressList is the user's address book plus applied-for addresses not in it.
type AddressList struct {
	IP      string         `json:"ip"`
	MAC     string         `json:"mac,omitempty"`
	Saved   []AddressEntry `json:"saved"`
	Unsaved []AddressEntry `json:"unsaved"`
}

type addrKey struct{ typ, value string }

// Addresses lists the user's addresses and what each can reach. Accesses come
// from one Home query and are grouped in memory.
func (s *Service) Addresses(ctx context.Context, itcode, ip string) (*AddressList, error) {
	home, err := s.Home(ctx, itcode, ip)
	if err != nil {
		return nil, err
	}
	addrs, err := s.st.AddressesByUser(ctx, itcode)
	if err != nil {
		return nil, err
	}
	groups := map[addrKey][]Access{}
	var order []addrKey
	for _, a := range home.Accesses {
		k := addrKey{a.TargetType, a.TargetValue}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], a)
	}
	out := &AddressList{IP: home.IP, MAC: home.MAC, Saved: []AddressEntry{}, Unsaved: []AddressEntry{}}
	for _, a := range addrs {
		k := addrKey{a.TargetType, a.TargetValue}
		acc := groups[k]
		if acc == nil {
			acc = []Access{}
		}
		delete(groups, k)
		out.Saved = append(out.Saved, AddressEntry{Address: a, Accesses: acc})
	}
	for _, k := range order {
		if acc, ok := groups[k]; ok {
			out.Unsaved = append(out.Unsaved, AddressEntry{
				Address:  store.Address{Itcode: itcode, TargetType: k.typ, TargetValue: k.value},
				Accesses: acc,
			})
		}
	}
	return out, nil
}

// normalizeAddress validates a single IPv4 address or MAC. CIDRs are refused
// so a user cannot open a port to a whole network.
func normalizeAddress(typ, value string) (string, error) {
	value = strings.TrimSpace(value)
	switch typ {
	case "ip":
		if strings.Contains(value, "/") {
			return "", fail(CodeInvalid, "只能添加单个 IPv4 地址，不支持网段")
		}
		v, err := policy.NormalizeIP(value)
		if err != nil {
			return "", fail(CodeInvalid, "IP 地址不合法（仅支持 IPv4）")
		}
		return v, nil
	case "mac":
		v, err := policy.NormalizeMAC(value)
		if err != nil {
			return "", fail(CodeInvalid, "MAC 地址不合法")
		}
		return v, nil
	}
	return "", fail(CodeInvalid, "地址类型必须是 ip 或 mac")
}

func normalizeLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > maxLabelLen {
		return "", fail(CodeInvalid, "备注不超过 %d 个字符", maxLabelLen)
	}
	return label, nil
}

// AddAddress saves an IP or MAC to the user's address book.
func (s *Service) AddAddress(ctx context.Context, itcode, typ, value, label string) (*store.Address, error) {
	v, err := normalizeAddress(typ, value)
	if err != nil {
		return nil, err
	}
	if label, err = normalizeLabel(label); err != nil {
		return nil, err
	}
	a := &store.Address{Itcode: itcode, TargetType: typ, TargetValue: v, Label: label}
	if err := s.st.CreateAddress(ctx, a); errors.Is(err, store.ErrConflict) {
		return nil, fail(CodeConflict, "地址已存在")
	} else if err != nil {
		return nil, err
	}
	s.al.Log(ctx, audit.Entry{Actor: itcode, Action: "address_add", OK: true,
		Detail: map[string]any{"id": a.ID, "target_type": typ, "target_value": v, "label": label}})
	return a, nil
}

// UpdateAddress changes the label of one of the user's addresses.
func (s *Service) UpdateAddress(ctx context.Context, itcode string, id int64, label string) error {
	label, err := normalizeLabel(label)
	if err != nil {
		return err
	}
	if err := addrErr(s.st.UpdateAddressLabel(ctx, itcode, id, label)); err != nil {
		return err
	}
	s.al.Log(ctx, audit.Entry{Actor: itcode, Action: "address_update", OK: true,
		Detail: map[string]any{"id": id, "label": label}})
	return nil
}

// DeleteAddress removes an address; applications made with it are kept.
func (s *Service) DeleteAddress(ctx context.Context, itcode string, id int64) error {
	a, err := s.st.AddressByID(ctx, itcode, id)
	if err := addrErr(err); err != nil {
		return err
	}
	if err := addrErr(s.st.DeleteAddress(ctx, itcode, id)); err != nil {
		return err
	}
	s.al.Log(ctx, audit.Entry{Actor: itcode, Action: "address_delete", OK: true,
		Detail: map[string]any{"id": id, "target_type": a.TargetType, "target_value": a.TargetValue}})
	return nil
}

func addrErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return fail(CodeNotFound, "地址不存在")
	}
	return err
}
