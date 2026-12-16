package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"strings"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// Push sends Web Push notifications. Texts are keys translated per player language.
type Push struct {
	db         *sql.DB
	public     string
	private    string
	subscriber string
}

var pushTexts = map[string]map[string][2]string{
	"notify.tr": {
		"cs": {"Ústředí: hra pokračuje", "Začala další fáze. Otevřete aplikaci."},
		"en": {"HQ: the game moves on", "A new phase has begun. Open the app."},
	},
	"notify.dead": {
		"cs": {"Jste mimo hru", "Vyzvedněte si černou nálepku. Dál už jen mlčte a bavte se."},
		"en": {"You are out", "Collect your black sticker. Keep quiet and enjoy the party."},
	},
	"notify.dm": {
		"cs": {"Soukromá zpráva", "Někdo z agentů vám píše."},
		"en": {"Private message", "An agent wrote to you."},
	},
	"notify.traitors": {
		"cs": {"Nová zpráva", "Podívejte se do aplikace."},
		"en": {"New message", "Check the app."},
	},
	"notify.locked": {
		"cs": {"Ústředí: role zapsány", "Výběr skončil. Otevřete svou složku, agente."},
		"en": {"HQ: roles assigned", "Selection is over. Open your dossier, agent."},
	},
	"notify.faction": {
		"cs": {"Šifrovaná depeše", "Nová zpráva ve frakčním kanálu."},
		"en": {"Encrypted dispatch", "New message in your faction channel."},
	},
	"notify.money": {
		"cs": {"Švýcarský účet", "Na váš účet dorazily dukáty. Na nic se neptejte."},
		"en": {"Swiss account", "Ducats have arrived in your account. Ask no questions."},
	},
	"notify.phase": {
		"cs": {"Ústředí hlásí změnu", "Hra vstoupila do nové fáze."},
		"en": {"HQ reports a change", "The game has entered a new phase."},
	},
	"notify.seduced": {
		"cs": {"Svádění úspěšné", "Oběť podlehla vašemu šarmu. Výsledek najdete v Akcích."},
		"en": {"Seduction successful", "The target fell for your charm. See the result in Actions."},
	},
	"notify.caught": {
		"cs": {"Byl jste dopaden", "Někdo vás přistihl s jedem v ruce. Ústředí účtuje pokutu."},
		"en": {"You were caught", "Someone caught you red-handed with poison. HQ charges a fine."},
	},
	"notify.hq": {
		"cs": {"Ústředí hlásí", "Nové hlášení na Veřejné. Čtěte pozorně."},
		"en": {"HQ reports", "A new HQ report on the Public channel. Read carefully."},
	},
	"notify.guarded": {
		"cs": {"Zasáhl vás jed", "Vzal jste jed za svého chráněnce. Jste paralyzován, ale hrdina."},
		"en": {"Poisoned", "You took the poison for your protégé. Paralyzed, but a hero."},
	},
	"notify.blocked": {
		"cs": {"Odražená prověrka", "Analytik se zajímal o vašeho chráněnce. Nic se nedozvěděl."},
		"en": {"Inquiry blocked", "An analyst was asking about your protégé. They learned nothing."},
	},
	"notify.healed": {
		"cs": {"Jste zpátky", "Medik vás vyléčil. Paralýza skončila."},
		"en": {"You are back", "A medic cured you. The paralysis is over."},
	},
	"notify.awake": {
		"cs": {"Probuzení", "Spící agent se probouzí. Ve složce máte novou schopnost."},
		"en": {"Awakening", "The sleeper wakes up. Your dossier shows a new ability."},
	},
	"notify.missionApproved": {
		"cs": {"Mise splněna", "Ústředí uznalo vaši misi. Odměna je připsána."},
		"en": {"Mission accomplished", "HQ accepted your mission. The reward has been paid."},
	},
	"notify.missionRejected": {
		"cs": {"Mise neuznána", "Ústředí vaši misi neuznalo. Zkuste to znovu a lépe."},
		"en": {"Mission rejected", "HQ did not accept your mission. Try again, and better."},
	},
	"notify.selection": {
		"cs": {"Nasazení začíná", "Vyberte si frakci a role. Ústředí čeká."},
		"en": {"Deployment begins", "Pick your faction and roles. HQ is waiting."},
	},
}

func newPush(db *sql.DB, publicURL string) (*Push, error) {
	pub, ok1 := getSetting(db, "vapid_public")
	priv, ok2 := getSetting(db, "vapid_private")
	if !ok1 || !ok2 {
		var err error
		priv, pub, err = webpush.GenerateVAPIDKeys()
		if err != nil {
			return nil, err
		}
		if err := setSetting(db, "vapid_public", pub); err != nil {
			return nil, err
		}
		if err := setSetting(db, "vapid_private", priv); err != nil {
			return nil, err
		}
	}
	sub := "agentgame@example.com"
	if strings.HasPrefix(publicURL, "https://") {
		sub = publicURL
	}
	return &Push{db: db, public: pub, private: priv, subscriber: sub}, nil
}

type pushTarget struct {
	id       int64
	lang     string
	endpoint string
	p256dh   string
	auth     string
}

// notify sends a notification to the given players in the background.
func (p *Push) notify(playerIDs []int64, key string) {
	if len(playerIDs) == 0 {
		return
	}
	var targets []pushTarget
	for _, pid := range playerIDs {
		rows, err := p.db.Query(`SELECT s.id, pl.lang, s.endpoint, s.p256dh, s.auth FROM push_subs s
			JOIN players pl ON pl.id = s.player_id WHERE s.player_id = ?`, pid)
		if err != nil {
			continue
		}
		for rows.Next() {
			var t pushTarget
			if rows.Scan(&t.id, &t.lang, &t.endpoint, &t.p256dh, &t.auth) == nil {
				targets = append(targets, t)
			}
		}
		rows.Close()
	}
	go func() {
		for _, t := range targets {
			texts := pushTexts[key]
			tx, ok := texts[t.lang]
			if !ok {
				tx = texts["cs"]
			}
			payload, _ := json.Marshal(map[string]string{"title": tx[0], "body": tx[1], "url": "/app"})
			resp, err := webpush.SendNotification(payload, &webpush.Subscription{
				Endpoint: t.endpoint,
				Keys:     webpush.Keys{P256dh: t.p256dh, Auth: t.auth},
			}, &webpush.Options{
				Subscriber:      p.subscriber,
				VAPIDPublicKey:  p.public,
				VAPIDPrivateKey: p.private,
				TTL:             300,
				Urgency:         webpush.UrgencyHigh,
			})
			if err != nil {
				log.Printf("push: %v", err)
				continue
			}
			resp.Body.Close()
			if resp.StatusCode == 404 || resp.StatusCode == 410 {
				_, _ = p.db.Exec("DELETE FROM push_subs WHERE id = ?", t.id)
			}
		}
	}()
}
