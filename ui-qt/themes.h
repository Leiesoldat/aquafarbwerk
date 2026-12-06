// Color themes for the settings window: the system's look (the default) or one of a few popular
// palettes, applied as a Fusion style palette. The window's own widgets draw from the palette,
// so they follow the theme. The choice is kept with QSettings (~/.config/aquapx/settings-window.conf).
#pragma once

#include <QApplication>
#include <QColor>
#include <QPalette>
#include <QSettings>
#include <QString>
#include <QStyle>
#include <QStyleFactory>
#include <vector>

struct ColorTheme {
    QString id, name;
    // window, base (fields, lists), alternate base, text, button, highlight, highlighted text,
    // mid (borders, tracks), placeholder (dim text), link
    const char *window, *base, *alt, *text, *button, *highlight, *highlightText, *mid, *placeholder, *link;
};

inline const std::vector<ColorTheme> &colorThemes()
{
    static const std::vector<ColorTheme> themes = {
        {QStringLiteral("nord"), QStringLiteral("Nord"), "#2e3440", "#3b4252", "#434c5e", "#eceff4", "#3b4252",
         "#88c0d0", "#2e3440", "#4c566a", "#8b95a7", "#81a1c1"},
        {QStringLiteral("catppuccin-mocha"), QStringLiteral("Catppuccin Mocha"), "#1e1e2e", "#181825", "#313244",
         "#cdd6f4", "#313244", "#89b4fa", "#1e1e2e", "#45475a", "#7f849c", "#89b4fa"},
        {QStringLiteral("catppuccin-latte"), QStringLiteral("Catppuccin Latte"), "#eff1f5", "#e6e9ef", "#dce0e8",
         "#4c4f69", "#ccd0da", "#1e66f5", "#eff1f5", "#bcc0cc", "#8c8fa1", "#1e66f5"},
        {QStringLiteral("one-dark"), QStringLiteral("Atom One Dark"), "#282c34", "#21252b", "#2c313a", "#abb2bf",
         "#2c313a", "#61afef", "#282c34", "#3e4451", "#5c6370", "#61afef"},
        {QStringLiteral("one-light"), QStringLiteral("Atom One Light"), "#fafafa", "#ffffff", "#f0f0f1", "#383a42",
         "#eaeaeb", "#4078f2", "#ffffff", "#d0d0d0", "#a0a1a7", "#4078f2"},
        {QStringLiteral("material"), QStringLiteral("Material"), "#263238", "#1e272c", "#2e3c43", "#eeffff",
         "#2e3c43", "#80cbc4", "#263238", "#37474f", "#607d8b", "#82aaff"},
        {QStringLiteral("monokai"), QStringLiteral("Monokai"), "#272822", "#1e1f1c", "#3e3d32", "#f8f8f2", "#3e3d32",
         "#a6e22e", "#272822", "#49483e", "#75715e", "#66d9ef"},
        {QStringLiteral("solarized-dark"), QStringLiteral("Solarized Dark"), "#002b36", "#073642", "#0a3f4c",
         "#93a1a1", "#073642", "#268bd2", "#fdf6e3", "#586e75", "#657b83", "#2aa198"},
        {QStringLiteral("solarized-light"), QStringLiteral("Solarized Light"), "#fdf6e3", "#eee8d5", "#f5efdc",
         "#586e75", "#eee8d5", "#268bd2", "#fdf6e3", "#93a1a1", "#93a1a1", "#2aa198"},
    };
    return themes;
}

inline QPalette themePalette(const ColorTheme &t)
{
    QPalette p;
    const QColor window(t.window), base(t.base), alt(t.alt), text(t.text), button(t.button), hl(t.highlight),
        hlText(t.highlightText), mid(t.mid), dim(t.placeholder), link(t.link);
    for (QPalette::ColorGroup g : {QPalette::Active, QPalette::Inactive, QPalette::Disabled}) {
        const bool off = g == QPalette::Disabled;
        p.setColor(g, QPalette::Window, window);
        p.setColor(g, QPalette::WindowText, off ? dim : text);
        p.setColor(g, QPalette::Base, base);
        p.setColor(g, QPalette::AlternateBase, alt);
        p.setColor(g, QPalette::ToolTipBase, alt);
        p.setColor(g, QPalette::ToolTipText, text);
        p.setColor(g, QPalette::PlaceholderText, dim);
        p.setColor(g, QPalette::Text, off ? dim : text);
        p.setColor(g, QPalette::Button, button);
        p.setColor(g, QPalette::ButtonText, off ? dim : text);
        p.setColor(g, QPalette::BrightText, hl.lighter(130));
        p.setColor(g, QPalette::Highlight, off ? mid : hl);
        p.setColor(g, QPalette::HighlightedText, hlText);
        p.setColor(g, QPalette::Link, link);
        p.setColor(g, QPalette::LinkVisited, link.darker(120));
        p.setColor(g, QPalette::Light, button.lighter(130));
        p.setColor(g, QPalette::Midlight, button.lighter(115));
        p.setColor(g, QPalette::Mid, mid);
        p.setColor(g, QPalette::Dark, window.darker(130));
        p.setColor(g, QPalette::Shadow, QColor(0, 0, 0, 160));
    }
    return p;
}

// ThemeManager remembers the system's style and palette, so "System" can go back to them.
class ThemeManager
{
public:
    ThemeManager() : systemStyle_(QApplication::style()->name()), systemPalette_(QApplication::palette()) {}

    static QString saved()
    {
        return QSettings(QStringLiteral("aquapx"), QStringLiteral("settings-window"))
            .value(QStringLiteral("theme"), QStringLiteral("system"))
            .toString();
    }

    // apply switches to theme id ("system" or a colorThemes() id) and keeps the choice.
    void apply(const QString &id)
    {
        const ColorTheme *t = nullptr;
        for (const ColorTheme &c : colorThemes())
            if (c.id == id)
                t = &c;
        if (t) {
            QApplication::setStyle(QStyleFactory::create(QStringLiteral("Fusion")));
            QApplication::setPalette(themePalette(*t));
        } else {
            QApplication::setStyle(QStyleFactory::create(systemStyle_));
            QApplication::setPalette(systemPalette_);
        }
        QSettings(QStringLiteral("aquapx"), QStringLiteral("settings-window"))
            .setValue(QStringLiteral("theme"), t ? id : QStringLiteral("system"));
    }

private:
    QString systemStyle_;
    QPalette systemPalette_;
};
