// Animated previews of the D5 Next / LEAKSHIELD lighting effects, like the LED rows in
// aquasuite's "Select LED mode" list: effectFrame approximates an effect on a row of LEDs at a
// moment in time, EffectStrip draws and animates it. The real effects run on the device; these
// only show how the modes differ.
#pragma once

#include <QColor>
#include <QHideEvent>
#include <QPainter>
#include <QShowEvent>
#include <QTimer>
#include <QWidget>

#include <algorithm>
#include <cmath>
#include <vector>

namespace fx {

inline const QColor kDark(45, 45, 45);

// rnd is a repeatable pseudo-random number in [0, 1) for (a, b).
inline double rnd(int a, int b)
{
    unsigned x = unsigned(a) * 73856093u ^ unsigned(b) * 19349663u;
    x ^= x >> 13;
    x *= 0x5bd1e995u;
    x ^= x >> 15;
    return (x % 10007u) / 10007.0;
}

inline QColor scaled(const QColor &c, double v)
{
    v = std::clamp(v, 0.0, 1.0);
    return QColor::fromRgbF(c.redF() * v, c.greenF() * v, c.blueF() * v);
}

inline QColor mix(const QColor &a, const QColor &b, double f)
{
    f = std::clamp(f, 0.0, 1.0);
    return QColor::fromRgbF(a.redF() + (b.redF() - a.redF()) * f, a.greenF() + (b.greenF() - a.greenF()) * f,
                            a.blueF() + (b.blueF() - a.blueF()) * f);
}

inline QColor hue(double h, double v = 1)
{
    h -= std::floor(h);
    return QColor::fromHsvF(h, 1, std::clamp(v, 0.0, 1.0));
}

inline double hueOf(const QColor &c)
{
    const double h = c.hsvHueF();
    return h < 0 ? 0 : h;
}

// demoColour is the colour a mode picker shows an effect in (as aquasuite's list does), so
// the cards differ at a glance.
inline QColor demoColour(const QString &name)
{
    static const std::vector<std::pair<const char *, QColor>> demo = {
        {"static", QColor(255, 170, 0)},  {"breathing", QColor(230, 230, 0)}, {"colorshift", QColor(255, 0, 200)},
        {"colorchange", QColor(0, 220, 230)}, {"blinking", QColor(0, 220, 60)},  {"sequence", QColor(0, 200, 200)},
        {"scanner", QColor(255, 30, 30)},  {"laser", QColor(40, 40, 255)},     {"wave", QColor(255, 20, 20)},
        {"rain", QColor(230, 230, 230)},   {"snowfall", QColor(255, 255, 255)}, {"stardust", QColor(255, 255, 255)},
    };
    for (const auto &[n, c] : demo)
        if (name == QLatin1String(n))
            return c;
    return QColor(40, 120, 255);
}

// effectFrame returns n LED colours for mode name at time t (seconds), with base colour c.
// Sensor and Blend modes (names with a "-") follow a slowly moving pretend reading.
inline std::vector<QColor> effectFrame(const QString &name, double t, int n, const QColor &c)
{
    std::vector<QColor> out(n, kDark);
    const double h = hueOf(c);
    const double reading = 0.5 + 0.45 * std::sin(t * 0.9); // a pretend sensor value, 0..1
    const QString kind = name.section(QLatin1Char('-'), -1);
    const bool dataMode = name.contains(QLatin1Char('-'));

    if (name == QLatin1String("off")) {
        return out;
    } else if (name == QLatin1String("status")) {
        const double f = 0.5 - 0.5 * std::cos(t * 2 * M_PI / 6);
        out.assign(n, mix(QColor(235, 235, 235), QColor(255, 110, 0), f));
    } else if (name == QLatin1String("rainbow")) {
        for (int i = 0; i < n; i++)
            out[i] = hue(double(i) / n - t * 0.15);
    } else if (name == QLatin1String("swipingrainbow")) {
        const double period = 1.6, step = std::floor(t / period);
        const double front = std::fmod(t, period) / period * (n + 4);
        for (int i = 0; i < n; i++) {
            const bool swept = i < front;
            out[i] = hue((step + (swept ? 1 : 0)) * 0.17);
            if (std::abs(i - front) < 1.5)
                out[i] = QColor(250, 250, 250);
        }
    } else if (name == QLatin1String("static") || name == QLatin1String("preset")) {
        out.assign(n, c);
    } else if (name == QLatin1String("breathing")) {
        out.assign(n, scaled(c, 0.1 + 0.9 * (0.5 - 0.5 * std::cos(t * 2 * M_PI / 3))));
    } else if (name == QLatin1String("colorshift")) {
        const double swing = std::sin(t * 2 * M_PI / 4);
        for (int i = 0; i < n; i++)
            out[i] = hue(h - 0.17 * (0.5 + 0.5 * swing) * double(i) / n);
    } else if (name == QLatin1String("colorchange")) {
        out.assign(n, hue(h + t * 0.08));
    } else if (name == QLatin1String("blinking")) {
        out.assign(n, std::fmod(t, 1.0) < 0.5 ? c : scaled(c, 0.18));
    } else if (name == QLatin1String("colorsequence")) {
        const double speed = 14, pos = t * speed;
        const int k = int(pos / n);
        const double front = std::fmod(pos, n);
        for (int i = 0; i < n; i++) {
            const QColor now = hue(-k * 0.09), before = hue(-(k - 1) * 0.09);
            out[i] = i < front ? mix(before, now, front - i) : before;
        }
    } else if (name == QLatin1String("sequence")) {
        const int len = 8;
        const double head = std::fmod(t * 12, n + len);
        for (int i = 0; i < n; i++) {
            const double d = head - i;
            if (d >= 0 && d < len)
                out[i] = scaled(c, 1 - d / len);
        }
    } else if (name == QLatin1String("scanner")) {
        const double p = std::fmod(t / 2.4, 2.0), x = (p < 1 ? p : 2 - p) * (n - 1);
        const bool right = p < 1;
        for (int i = 0; i < n; i++) {
            const double d = right ? x - i : i - x;
            if (d >= 0 && d < 7)
                out[i] = mix(c, hue(h + 0.12), d / 7).darker(100 + int(d * 25));
        }
    } else if (name == QLatin1String("laser")) {
        const int len = 6;
        const double head = std::fmod(t * 20, n + len);
        for (int i = 0; i < n; i++) {
            const double d = head - i;
            if (d >= 0 && d < len)
                out[i] = mix(hue(h - 0.15), c, d / len);
        }
    } else if (name == QLatin1String("wave")) {
        for (int i = 0; i < n; i++) {
            const double v = 0.5 + 0.5 * std::sin((double(i) / 6 - t * 1.5) * M_PI);
            out[i] = scaled(c, v * v);
        }
    } else if (name == QLatin1String("flame")) {
        const int frame = int(t * 10);
        const double f = t * 10 - frame;
        for (int i = 0; i < n; i++) {
            const double a = rnd(i, frame), b = rnd(i, frame + 1), v = a + (b - a) * f;
            out[i] = QColor::fromHsvF(0.03 + 0.07 * v, 1, 0.25 + 0.55 * v);
        }
    } else if (name == QLatin1String("rain") || name == QLatin1String("snowfall") || name == QLatin1String("stardust")) {
        const bool rain = name == QLatin1String("rain"), stardust = name == QLatin1String("stardust");
        const QColor bg = rain ? scaled(c, 0.12) : QColor(20, 20, 20);
        out.assign(n, bg);
        const double rate = rain ? 6 : 3;
        const int now = int(t * rate);
        for (int k = now - 8; k <= now; k++) { // recent drops/flakes, each fading out
            const int at = int(rnd(k, 7) * n);
            const double age = t * rate - k;
            if (age < 0 || age > 8)
                continue;
            const double v = stardust ? std::max(0.0, 1 - age / 3) : std::max(0.0, 1 - age / 8);
            const int pos = rain ? (at + int(age * 2)) % n : at;
            out[pos] = mix(bg, c, v);
        }
    } else if (name == QLatin1String("colorswitch") || (dataMode && kind == QLatin1String("switch"))) {
        out.assign(n, hue(0.33 * (1 - reading)));
    } else if (name == QLatin1String("bargraph") || (dataMode && kind == QLatin1String("bar"))) {
        const int lit = int(std::round(reading * n));
        for (int i = 0; i < lit; i++) {
            const double f = double(i) / n;
            out[i] = f < 0.25 ? QColor(30, 110, 255) : f < 0.75 ? QColor(240, 230, 40) : QColor(245, 245, 245);
        }
    } else if (name == QLatin1String("colorgradient")) {
        for (int i = 0; i < n; i++)
            out[i] = hue(h + 0.3 * double(i) / n);
    } else if (name == QLatin1String("soundbars")) {
        const int lit = int(n * (0.3 + 0.6 * rnd(int(t * 6), 3)));
        for (int i = 0; i < lit; i++)
            out[i] = hue(0.33 - 0.5 * double(i) / n);
    } else if (name == QLatin1String("soundflash")) {
        const double beat = std::fmod(t, 0.6) / 0.6;
        out.assign(n, scaled(QColor(30, 60, 255), 1 - beat * 0.8));
    } else if (name == QLatin1String("soundslider")) {
        for (int i = 0; i < n; i++)
            out[i] = scaled(hue(0.33 - 0.2 * double(i) / n), 0.3 + 0.7 * rnd(i, int(t * 8)));
    } else if (name == QLatin1String("soundshift")) {
        for (int i = 0; i < n; i++)
            out[i] = rnd(i + int(t * 6), 5) > 0.55 ? hue(0.4 + 0.4 * rnd(i, 9)) : kDark;
    } else if (name == QLatin1String("ambientpx")) {
        for (int i = 0; i < n; i++)
            out[i] = QColor::fromHsvF(std::fmod(0.25 + 0.7 * double(i) / n + t * 0.02, 1.0), 0.35, 0.95);
    } else if (dataMode && kind == QLatin1String("bright")) {
        out.assign(n, scaled(c, 0.1 + 0.9 * reading));
    } else if (dataMode && kind == QLatin1String("sat")) {
        out.assign(n, QColor::fromHsvF(h, reading, 1));
    } else if (dataMode) { // gradient and Blend modes: from the colour towards its opposite
        out.assign(n, mix(c, hue(h + 0.5), reading));
    } else {
        out.assign(n, c);
    }
    return out;
}

} // namespace fx

// ---------------------------------------------------------------------------------------------
// EffectStrip: a row of LEDs showing an effect, animated while visible. setStatic shows fixed
// colours instead (e.g. a gradient of the chosen colours, or all off).

class EffectStrip : public QWidget
{
public:
    explicit EffectStrip(int leds, int cell, QWidget *parent = nullptr) : QWidget(parent), leds_(leds), cell_(cell)
    {
        setFixedSize(leds * (cell + 3), cell + 2);
        timer_.setInterval(40);
        QObject::connect(&timer_, &QTimer::timeout, this, [this] {
            t_ += 0.04;
            update();
        });
    }

    void setEffect(const QString &name, const QColor &colour)
    {
        name_ = name;
        colour_ = colour;
        static_.clear();
        if (isVisible() && !timer_.isActive())
            timer_.start();
        update();
    }
    void setStatic(const std::vector<QColor> &leds)
    {
        static_ = leds;
        static_.resize(leds_, fx::kDark);
        timer_.stop();
        update();
    }
    void setDimmed(bool dim)
    {
        dim_ = dim;
        update();
    }

protected:
    void showEvent(QShowEvent *) override
    {
        if (static_.empty() && !name_.isEmpty())
            timer_.start();
    }
    void hideEvent(QHideEvent *) override { timer_.stop(); }
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const std::vector<QColor> leds = static_.empty() ? fx::effectFrame(name_, t_, leds_, colour_) : static_;
        for (int i = 0; i < leds_; i++) {
            const QRectF r(1 + i * (cell_ + 3), 1, cell_, cell_);
            p.setPen(QPen(QColor(0, 0, 0, 160), 1));
            p.setBrush(dim_ ? fx::scaled(leds[i], 0.45) : leds[i]);
            p.drawRoundedRect(r, 2, 2);
        }
    }

private:
    int leds_, cell_;
    QString name_;
    QColor colour_ = QColor(40, 120, 255);
    std::vector<QColor> static_;
    QTimer timer_;
    double t_ = 0;
    bool dim_ = false;
};
