#!/bin/sh
(
    set -eu

    case "$(cat /data/g5tc-adblock/site)" in
        1) PREFIX=192.168.8;;
        2) PREFIX=192.168.254;;
        *) exit 1;;
    esac
    GW=$PREFIX.1
    LAN=$PREFIX.0/24
    VIP=$(cat /data/g5tc-deploy/web-vip)
    HOST=$(cat /data/g5tc-deploy/web-host)
    case "$VIP" in "$PREFIX".*) ;; *) exit 1;; esac
    [ "$VIP" != "$GW" ]

    remove_nat() {
        iptables -w 2 -t nat -D PREROUTING \
            -i br-lan -s "$LAN" -d "$VIP/32" \
            -p tcp --dport 443 \
            -j DNAT --to-destination "$GW:9446" 2>/dev/null || true
    }

    if [ "${1:-apply}" = stop ]; then
        ip addr del "$VIP/32" dev br-lan 2>/dev/null || true
        remove_nat

        if ! ip -4 addr show dev br-lan | grep -Fq "inet $VIP/"; then
            iptables -w 2 -D INPUT -d "$VIP/32" -j DROP 2>/dev/null || true
        fi
        exit 0
    fi

    cleanup() {
        RC=$?
        trap - EXIT
        if [ "$RC" -ne 0 ]; then
            ip addr del "$VIP/32" dev br-lan 2>/dev/null || true
            remove_nat
            logger -t g5tc-web "HTTPS network setup failed"
        fi
        exit "$RC"
    }

    trap cleanup EXIT

    ip -4 addr show dev br-lan 2>/dev/null |
        grep -Fq "inet $GW/24 " || exit 1

    STATUS=$(/data/g5tc-manager/g5tc-home-manager web-status)
    echo "$STATUS" | grep -qx 'standard_https=true'
    echo "$STATUS" | grep -qx "url=https://$HOST/"

    FIRST=$(iptables -w 2 -S INPUT |
        awk '$1=="-A" && $2=="INPUT" {print; exit}')

    [ "$FIRST" = "-A INPUT -j G5S2S_IN" ]

    if ! ip -4 addr show dev br-lan | grep -Fq "inet $VIP/32 "; then
        arping -D -I br-lan -c 3 -w 5 "$VIP"
    fi

    SECOND=$(iptables -w 2 -S INPUT |
        awk '$1=="-A" && $2=="INPUT" {if(++n==2){print;exit}}')

    if [ "$SECOND" != "-A INPUT -d $VIP/32 -j DROP" ]; then
        iptables -w 2 -I INPUT 2 -d "$VIP/32" -j DROP
    fi

    iptables -w 2 -t nat -C PREROUTING \
        -i br-lan -s "$LAN" -d "$VIP/32" \
        -p tcp --dport 443 \
        -j DNAT --to-destination "$GW:9446" 2>/dev/null ||
    iptables -w 2 -t nat -I PREROUTING 1 \
        -i br-lan -s "$LAN" -d "$VIP/32" \
        -p tcp --dport 443 \
        -j DNAT --to-destination "$GW:9446"

    if ! ip -4 addr show dev br-lan | grep -Fq "inet $VIP/32 "; then
        ip addr add "$VIP/32" dev br-lan
    fi

    echo "Home Protect HTTPS network ready"
)
