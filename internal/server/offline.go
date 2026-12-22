package server

import (
	"log"
	"net/http"

	"github.com/thatguy-za/webterm/internal/crypto"
)

// offlineCopyKey is off unless an admin turns it on: it is the one way saved
// secrets leave the server in bulk, to be encrypted and kept on a device.
const offlineCopyKey = "offline_copy"

func (s *Server) offlineCopyAllowed() bool {
	v, err := s.db.Setting(offlineCopyKey)
	return err == nil && v == "1"
}

func (s *Server) handleAllowOfflineCopy(w http.ResponseWriter, r *http.Request, _ *authed) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	v := "0"
	if in.Enabled {
		v = "1"
	}
	if err := s.db.SetSetting(offlineCopyKey, v); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": in.Enabled})
}

type offlineHost struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	Key      string `json:"key,omitempty"` // name of the SSH key it signs in with
}

type offlineKey struct {
	Name       string `json:"name"`
	PrivateKey string `json:"private_key"`
}

// handleOfflineCopy returns the user's hosts and keys with their secrets, for
// the browser to encrypt and keep. It needs the account password again.
func (s *Server) handleOfflineCopy(w http.ResponseWriter, r *http.Request, a *authed) {
	if !s.offlineCopyAllowed() {
		apiErr(w, http.StatusForbidden, "offline_copy_off")
		return
	}
	if !s.confirmPassword(w, r, a) {
		return
	}
	hosts, err := s.db.ListHosts(a.user.ID)
	if err != nil {
		serverErr(w, err)
		return
	}
	ids, err := s.db.ListIdentities(a.user.ID)
	if err != nil {
		serverErr(w, err)
		return
	}
	keys := make([]offlineKey, 0, len(ids))
	names := map[string]string{}
	for _, i := range ids {
		pem, err := crypto.OpenSecret(s.master, a.sess.vk, i.ID, i.PrivateBlob)
		if err != nil {
			serverErr(w, err)
			return
		}
		names[i.ID] = i.Name
		keys = append(keys, offlineKey{Name: i.Name, PrivateKey: string(pem)})
		crypto.Zero(pem)
	}
	out := make([]offlineHost, 0, len(hosts))
	for _, h := range hosts {
		o := offlineHost{Name: h.Name, Protocol: h.Protocol, Address: h.Address, Port: h.Port,
			Username: h.Username, Key: names[h.IdentityID]}
		if h.PasswordBlob != nil {
			pw, err := crypto.OpenSecret(s.master, a.sess.vk, h.ID, h.PasswordBlob)
			if err != nil {
				serverErr(w, err)
				return
			}
			o.Password = string(pw)
			crypto.Zero(pw)
		}
		out = append(out, o)
	}
	log.Printf("offline copy of saved credentials made for %s", a.user.Username)
	writeJSON(w, http.StatusOK, map[string]any{"hosts": out, "keys": keys})
}
